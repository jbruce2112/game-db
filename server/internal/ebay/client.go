package ebay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"game-db/internal/barcode"
)

// ErrRateLimited means eBay is refusing calls until the quota resets.
var ErrRateLimited = errors.New("ebay rate limit reached")

const (
	apiBase    = "https://api.ebay.com"
	tokenURL   = "https://api.ebay.com/identity/v1/oauth2/token"
	browsePath = "/buy/browse/v1/item_summary/search"
	videoGames = "139973"
	scope      = "https://api.ebay.com/oauth/api_scope"
	defaultMkt = "EBAY_US"
)

type Client struct {
	ClientID     string
	ClientSecret string
	Marketplace  string
	HTTP         *http.Client
	BaseURL      string
	TokenURL     string

	mu       sync.Mutex
	token    string
	tokenExp time.Time
	lastReq  time.Time
}

func New(clientID, secret, marketplace string) *Client {
	if marketplace == "" {
		marketplace = defaultMkt
	}
	return &Client{
		ClientID:     strings.TrimSpace(clientID),
		ClientSecret: strings.TrimSpace(secret),
		Marketplace:  marketplace,
		HTTP:         &http.Client{Timeout: 20 * time.Second},
		BaseURL:      apiBase,
		TokenURL:     tokenURL,
	}
}

// Quote holds lower-quartile asking prices. A nil price means there were too few
// matching listings to trust one.
type Quote struct {
	Name     string
	Console  string
	URL      string
	Loose    *int
	CIB      *int
	New      *int
	Listings int
}

func (c *Client) Quote(ctx context.Context, title, platform, region, edition, code string) (Quote, error) {
	t := newTarget(title, platform, region)
	t.addEdition(edition)
	seen := map[string]bool{}
	var matched []match
	add := func(in []listing, byBarcode bool) {
		for _, l := range in {
			if l.ID != "" && seen[l.ID] {
				continue
			}
			b, ok := t.classify(l, byBarcode)
			if !ok {
				continue
			}
			seen[l.ID] = true
			matched = append(matched, match{listing: l, bucket: b})
		}
	}

	if code != "" {
		for _, gtin := range barcode.Variants(code) {
			found, err := c.search(ctx, "", gtin)
			if err != nil {
				return Quote{}, err
			}
			if len(found) > 0 {
				t.inferEditions(found)
				add(found, true)
				break
			}
		}
	}
	p := priceBuckets(matched)
	if q := t.query(title, platform); q != "" && t.hasTitle {
		// The second search helps sellers' complete copies surface when the
		// first is mostly unlabelled.
		for _, extra := range []string{"", " complete"} {
			if p.CIB != nil && (extra != "" || (p.Loose != nil && p.New != nil)) {
				break
			}
			found, err := c.search(ctx, q+extra, "")
			if err != nil {
				return Quote{}, err
			}
			add(found, false)
			p = priceBuckets(matched)
		}
	}

	out := Quote{
		Name:     title,
		Console:  platform,
		URL:      SearchURL(strings.Join(append([]string{title}, t.named...), " "), platform, code),
		Loose:    p.Loose,
		CIB:      p.CIB,
		New:      p.New,
		Listings: len(matched),
	}
	if title == "" && len(matched) > 0 {
		out.Name = matched[0].Title
	}
	return out, nil
}

// query is the keyword search, naming the release when the title doesn't.
func (t target) query(title, platform string) string {
	parts := append([]string{title, platform}, t.named...)
	var inferred []string
	for e := range t.inferred {
		inferred = append(inferred, e)
	}
	sort.Strings(inferred)
	parts = append(parts, inferred...)
	switch t.region {
	case "jp":
		parts = append(parts, "Japan")
	case "eu", "au":
		parts = append(parts, "PAL")
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func SearchURL(title, platform, code string) string {
	q := strings.TrimSpace(code)
	if q == "" {
		q = strings.TrimSpace(title + " " + platform)
	}
	return "https://www.ebay.com/sch/" + videoGames + "/i.html?_nkw=" + url.QueryEscape(q)
}

type listing struct {
	ID          string
	Seller      string
	Title       string
	Cents       int
	Currency    string
	Condition   string
	ConditionID string
	Variations  bool // one listing for several items, priced from the cheapest
}

func (c *Client) search(ctx context.Context, q, gtin string) ([]listing, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	c.throttle()
	vals := url.Values{}
	vals.Set("limit", "200")
	vals.Set("category_ids", videoGames)
	if gtin != "" {
		vals.Set("gtin", gtin)
	} else {
		vals.Set("q", q)
	}
	base := c.BaseURL
	if base == "" {
		base = apiBase
	}
	u := strings.TrimRight(base, "/") + browsePath + "?" + vals.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	mkt := c.Marketplace
	if mkt == "" {
		mkt = defaultMkt
	}
	req.Header.Set("X-EBAY-C-MARKETPLACE-ID", mkt)
	req.Header.Set("User-Agent", "media-library/0.1 (self-hosted library)")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, ErrRateLimited
	}
	if res.StatusCode >= 400 {
		return nil, fmt.Errorf("ebay browse: HTTP %d %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		ItemSummaries []struct {
			ItemID    string `json:"itemId"`
			GroupType string `json:"itemGroupType"`
			Seller    struct {
				Username string `json:"username"`
			} `json:"seller"`
			Title       string `json:"title"`
			Condition   string `json:"condition"`
			ConditionID string `json:"conditionId"`
			Price       struct {
				Value    string `json:"value"`
				Currency string `json:"currency"`
			} `json:"price"`
		} `json:"itemSummaries"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]listing, 0, len(parsed.ItemSummaries))
	for _, it := range parsed.ItemSummaries {
		cents, ok := parseUSDCents(it.Price.Value, it.Price.Currency)
		if !ok || it.Title == "" {
			continue
		}
		out = append(out, listing{
			ID:          it.ItemID,
			Seller:      it.Seller.Username,
			Variations:  it.GroupType != "",
			Title:       it.Title,
			Cents:       cents,
			Currency:    it.Price.Currency,
			Condition:   it.Condition,
			ConditionID: it.ConditionID,
		})
	}
	return out, nil
}

func parseUSDCents(value, currency string) (int, bool) {
	if !strings.EqualFold(currency, "USD") {
		return 0, false
	}
	value = strings.TrimSpace(value)
	f, err := strconv.ParseFloat(value, 64)
	if err != nil || f < 0 {
		return 0, false
	}
	return int(f*100 + 0.5), true
}

func medianPtr(vals []int) *int {
	if len(vals) == 0 {
		return nil
	}
	cp := append([]int(nil), vals...)
	sort.Ints(cp)
	n := len(cp)
	var v int
	if n%2 == 1 {
		v = cp[n/2]
	} else {
		v = (cp[n/2-1] + cp[n/2] + 1) / 2
	}
	return &v
}

// lowerQuartilePtr is the value a quarter of the way up the sorted list,
// interpolated between its neighbors.
func lowerQuartilePtr(vals []int) *int {
	if len(vals) == 0 {
		return nil
	}
	cp := append([]int(nil), vals...)
	sort.Ints(cp)
	at := len(cp) - 1
	i, rem := at/4, at%4
	v := cp[i]
	if rem > 0 {
		v += ((cp[i+1]-v)*rem + 2) / 4
	}
	return &v
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.token != "" && time.Now().Before(c.tokenExp.Add(-time.Minute)) {
		t := c.token
		c.mu.Unlock()
		return t, nil
	}
	c.mu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("scope", scope)
	tu := c.TokenURL
	if tu == "" {
		tu = tokenURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tu, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.ClientID+":"+c.ClientSecret)))
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 400 {
		return "", fmt.Errorf("ebay token: HTTP %d %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return "", err
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("ebay token: empty")
	}
	exp := tok.ExpiresIn
	if exp <= 0 {
		exp = 7200
	}
	c.mu.Lock()
	c.token = tok.AccessToken
	c.tokenExp = time.Now().Add(time.Duration(exp) * time.Second)
	c.mu.Unlock()
	return tok.AccessToken, nil
}

func (c *Client) throttle() {
	c.mu.Lock()
	defer c.mu.Unlock()
	wait := 200*time.Millisecond - time.Since(c.lastReq)
	if wait > 0 {
		time.Sleep(wait)
	}
	c.lastReq = time.Now()
}
