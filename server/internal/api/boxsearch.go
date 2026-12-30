package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"game-db/internal/artwork"
	"game-db/internal/barcode"
	"game-db/internal/launchbox"
	"game-db/internal/model"
	"game-db/internal/store"
	"game-db/internal/tgdb"
)

const (
	// scanSource begins the source of art from the box art database.
	scanSource    = "launchbox:"
	barcodeSource = "barcode:"

	maxScansTried    = 8
	maxPicturesTried = 6
	maxPictureBytes  = 15 << 20
	// minPictureHeight leaves out thumbnails, unless there is nothing larger.
	minPictureHeight = 300
)

// boxPick collects pictures for one copy and keeps the best.
type boxPick struct {
	platform string
	reissue  bool // the copy is from a budget line
	edition  bool // special editions come in odd shapes

	source string
	data   []byte
	// spare is a picture to use when nothing better turns up.
	spareSource string
	spareData   []byte
}

func (p *boxPick) keepSpare(source string, data []byte) {
	if p.spareSource == "" {
		p.spareSource, p.spareData = source, data
	}
}

// rightLine reports whether the picture is of the budget line the copy is from,
// or of the regular box for a regular copy.
func (p *boxPick) rightLine(f artwork.Front) bool {
	return f.Reissue == p.reissue || !artwork.KnowsReissues(p.platform)
}

// boxArt is the result of a search. The source is empty when nothing showed the
// copy's box. Sure means that a look at the barcode couldn't improve it.
type boxArt struct {
	source string
	data   []byte
	sure   bool
}

// findBoxArt looks for a picture of the copy's box.
// It prefers, in order: a scan for the region, a product picture for the barcode,
// other LaunchBox art, and TheGamesDB.
func (h *Handler) findBoxArt(ctx context.Context, item model.Item, check store.BarcodeCheck) (boxArt, error) {
	pick := &boxPick{
		platform: launchbox.PlatformKey(item.Platform),
		reissue:  wantsReissue(item),
		edition:  hasEdition(item) && !wantsReissue(item),
	}
	var scans, others []launchbox.Front
	if h.launchbox != nil && h.launchbox.Ready() {
		fronts, err := h.launchbox.Find(ctx, boxTitle(item), item.Platform, copyRegion(item))
		if err != nil {
			return boxArt{}, err
		}
		for _, f := range fronts {
			if f.Kind == launchbox.Scan {
				scans = append(scans, f)
			} else {
				others = append(others, f)
			}
		}
	}
	steps := []func() error{
		func() error { return h.pickLaunchBox(ctx, pick, scans) },
		func() error { h.pickBarcodePicture(ctx, pick, item, check); return nil },
		func() error { return h.pickLaunchBox(ctx, pick, others) },
		func() error { return h.pickTGDB(ctx, pick, item) },
	}
	for i, step := range steps {
		if err := step(); err != nil {
			return boxArt{}, err
		}
		if pick.source != "" {
			return boxArt{pick.source, pick.data, i == 0}, nil
		}
	}
	return boxArt{pick.spareSource, pick.spareData, false}, nil
}

func (h *Handler) pickLaunchBox(ctx context.Context, pick *boxPick, fronts []launchbox.Front) error {
	for i, front := range fronts {
		if i == maxScansTried {
			return nil
		}
		raw, err := h.launchbox.Download(ctx, front.File)
		if err != nil {
			if launchbox.Gone(err) {
				continue
			}
			return err
		}
		f, err := artwork.CheckFront(raw, pick.platform)
		if err != nil {
			h.log.Warn("launchbox image", "file", front.File, "err", err)
			continue
		}
		if !pick.rightLine(f) {
			continue
		}
		source := scanSource + front.File
		if f.Fits && f.Marked && (front.Kind == launchbox.Scan || !f.Loose) {
			pick.source, pick.data = source, f.JPEG
			return nil
		}
		// Some real boxes have no logo strip, and special editions any shape.
		if front.Kind == launchbox.Scan && (f.Fits || pick.edition) {
			pick.keepSpare(source, f.JPEG)
		}
	}
	return nil
}

// pickBarcodePicture uses the shop pictures a product catalog has for the copy's
// barcode. They are of the right release, but some are photographed at an angle
// or are of a later budget version.
func (h *Handler) pickBarcodePicture(ctx context.Context, pick *boxPick, item model.Item, check store.BarcodeCheck) {
	if len(check.Images) == 0 || barcode.Mismatch(item.Title, item.Platform, check.ProductTitle) != "" {
		return
	}
	bestHeight := 0
	for i, link := range check.Images {
		if i == maxPicturesTried || ctx.Err() != nil {
			break
		}
		raw, err := h.downloadPicture(ctx, link)
		if err != nil {
			h.log.Info("barcode picture", "id", item.ID, "err", err)
			continue
		}
		f, err := artwork.CheckFront(raw, pick.platform)
		if err != nil || !f.Fits || !f.Marked || f.Loose || !pick.rightLine(f) {
			continue
		}
		if f.Height > bestHeight {
			bestHeight = f.Height
			pick.source, pick.data = barcodeSource+link, f.JPEG
		}
	}
	if bestHeight > 0 && bestHeight < minPictureHeight {
		pick.keepSpare(pick.source, pick.data)
		pick.source, pick.data = "", nil
	}
}

func (h *Handler) pickTGDB(ctx context.Context, pick *boxPick, item model.Item) error {
	// TheGamesDB doesn't say reliably which region a front is from, and most are
	// American, so it only fills in for copies that aren't known to be imports.
	region := copyRegion(item)
	if h.tgdb == nil || (region != "" && region != "us") {
		return nil
	}
	h.refreshTGDBPlatformsIfStale(ctx)
	platID := h.tgdbPlatformID(ctx, item.Platform)
	if platID == nil {
		return nil
	}
	game, err := h.tgdb.SearchFront(ctx, boxTitle(item), *platID)
	if errors.Is(err, tgdb.ErrNoFront) {
		return nil
	}
	if err != nil {
		return err
	}
	if !launchbox.SameName(game.Title, boxTitle(item)) {
		return nil // a close title is another game or edition
	}
	_, raw, err := h.tgdb.Download(ctx, game.FrontURL)
	if err != nil {
		return err
	}
	f, err := artwork.CheckFront(raw, pick.platform)
	if err != nil {
		h.log.Warn("tgdb image", "url", game.FrontURL, "err", err)
		return nil
	}
	if f.Fits && f.Marked && !f.Loose && pick.rightLine(f) {
		pick.source, pick.data = game.SourceID, f.JPEG
	}
	return nil
}

func (h *Handler) downloadPicture(ctx context.Context, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("not a web address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "media-library/0.1 (self-hosted library)")
	resp, err := h.pictures.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u.Host, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxPictureBytes))
}

// publicHTTPClient only connects to public addresses, because the links it is
// given come from a catalog that anyone can add to.
func publicHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(strings.Split(host, "%")[0])
			if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
				return fmt.Errorf("%s is not a public address", host)
			}
			return nil
		},
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second},
	}
}
