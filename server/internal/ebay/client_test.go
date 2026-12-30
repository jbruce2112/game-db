package ebay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type item struct {
	title, cond, price string
}

// browseServer answers barcode and keyword searches from fixed listings.
func browseServer(t *testing.T, byCode, byWords []item) (*Client, *[]string) {
	t.Helper()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/token") {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":7200}`))
			return
		}
		list, prefix := byWords, "q"
		if r.URL.Query().Get("gtin") != "" {
			list, prefix = byCode, "gtin"
		}
		queries = append(queries, prefix+"="+r.URL.Query().Get(prefix))
		out := []map[string]any{}
		for i, it := range list {
			out = append(out, map[string]any{
				"itemId": fmt.Sprintf("%s-%d", prefix, i), "title": it.title, "conditionId": it.cond,
				"price": map[string]string{"value": it.price, "currency": "USD"},
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"itemSummaries": out})
	}))
	t.Cleanup(srv.Close)
	c := New("id", "secret", "EBAY_US")
	c.HTTP = srv.Client()
	c.BaseURL = srv.URL
	c.TokenURL = srv.URL + "/identity/v1/oauth2/token"
	return c, &queries
}

func wantPrice(t *testing.T, name string, got *int, want int) {
	t.Helper()
	if want == 0 {
		if got != nil {
			t.Errorf("%s = %d, want none", name, *got)
		}
		return
	}
	if got == nil || *got != want {
		t.Errorf("%s = %v, want %d", name, deref(got), want)
	}
}

func deref(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func TestQuoteSortsNoisyListings(t *testing.T) {
	c, _ := browseServer(t, nil, []item{
		{"Super Mario Sunshine Nintendo GameCube CIB", "3000", "50.00"},
		{"Super Mario Sunshine (GameCube, 2002) Complete w/ Manual", "4000", "54.00"},
		{"Super Mario Sunshine GameCube case and manual", "5000", "58.00"},
		{"Super Mario Sunshine GameCube CIB", "3000", "400.00"},
		{"Super Mario Sunshine GameCube disc only", "3000", "19.00"},
		{"Super Mario Sunshine GameCube loose", "3000", "21.00"},
		{"Super Mario Sunshine Gamecube no manual", "3000", "25.00"},
		{"Super Mario Sunshine GameCube", "3000", "45.00"},
		{"Super Mario Sunshine Nintendo GameCube Sealed", "1000", "120.00"},
		{"Super Mario Sunshine GameCube open box", "1500", "60.00"},
		{"Super Mario Sunshine GameCube Player's Choice CIB", "3000", "30.00"},
		{"Super Mario Sunshine GameCube manual only", "3000", "9.00"},
		{"Super Mario Sunshine GameCube Japan CIB", "3000", "15.00"},
		{"Super Mario Sunshine lot of 10 GameCube", "3000", "5.00"},
	})
	q, err := c.Quote(context.Background(), "Super Mario Sunshine", "Nintendo GameCube", "us", "", "")
	if err != nil {
		t.Fatal(err)
	}
	wantPrice(t, "loose", q.Loose, 2000)
	wantPrice(t, "cib", q.CIB, 5200)
	wantPrice(t, "new", q.New, 0) // one sealed copy isn't enough
}

func TestQuoteLearnsEditionFromBarcode(t *testing.T) {
	c, queries := browseServer(t, []item{
		{"Halo 3 Limited Edition Xbox 360 complete", "3000", "20.00"},
		{"Halo 3 Limited Edition Steel Tin Xbox 360 CIB", "3000", "22.00"},
		{"Halo 3 Limited Edition complete", "3000", "24.00"},
		{"Halo 3 Xbox 360 complete", "3000", "8.00"},
	}, []item{
		{"Halo 3 Xbox 360 CIB", "3000", "7.00"},
		{"Halo 3 Xbox 360 CIB", "3000", "7.00"},
		{"Halo 3 Xbox 360 CIB", "3000", "7.00"},
	})
	q, err := c.Quote(context.Background(), "Halo 3", "Xbox 360", "", "", "882224444477")
	if err != nil {
		t.Fatal(err)
	}
	wantPrice(t, "cib", q.CIB, 2100)
	if last := (*queries)[len(*queries)-1]; last != "q=Halo 3 Xbox 360 limited" {
		t.Errorf("queries %v", *queries)
	}
}

func TestClassify(t *testing.T) {
	const none = bucket(-1)
	for _, tc := range []struct {
		title, platform, region string
		listing                 string
		cond                    string
		byBarcode               bool
		want                    bucket
	}{
		// platform
		{"Halo 3", "Xbox 360", "", "Halo 3 (Microsoft Xbox 360, 2007) CIB", "3000", false, bucketCIB},
		{"Halo 3", "Xbox 360", "", "Halo 3 CIB", "3000", false, none},
		{"Halo 3", "Xbox 360", "", "Halo 3 CIB", "3000", true, bucketCIB},
		{"FIFA 14", "PlayStation 3", "", "FIFA 14 Sony PlayStation PS4 CIB", "3000", true, none},
		{"Tomb Raider", "PlayStation", "", "Tomb Raider PlayStation PS2 CIB", "3000", false, none},
		{"Tomb Raider", "PlayStation", "", "Tomb Raider Sony PS1 CIB", "3000", false, bucketCIB},
		{"Tetris", "Game Boy", "", "Tetris Nintendo Gameboy cartridge", "3000", false, bucketLoose},
		{"Contra III: The Alien Wars", "Super Nintendo Entertainment System", "", "Contra 3 The Alien Wars SNES cart only", "3000", false, bucketLoose},
		{"Sonic the Hedgehog", "Sega Mega Drive/Genesis", "", "Sonic The Hedgehog Sega Genesis complete", "3000", false, bucketCIB},
		{"Forza Motorsport", "Xbox Series X|S", "", "Forza Motorsport Xbox Series X with case", "3000", false, bucketCIB},
		{"Mario Kart World", "Nintendo Switch", "", "Mario Kart World Nintendo Switch 2 CIB", "3000", false, none},
		{"Myst", "Odd System", "", "Myst Odd System CIB", "3000", false, bucketCIB},
		// sequels and shortened names
		{"Mario Party", "Nintendo 64", "", "Mario Party 2 N64 CIB", "3000", false, none},
		{"Mario Party 2", "Nintendo 64", "", "Mario Party N64 CIB", "3000", false, none},
		{"Final Fantasy X", "PlayStation 2", "", "Final Fantasy X-2 PS2 CIB", "3000", false, none},
		{"The Last of Us", "PlayStation 4", "", "Last of Us Part II PS4 CIB", "3000", false, none},
		{"Jak II", "PlayStation 2", "", "Jak and Daxter PlayStation 2 CIB", "3000", false, none},
		{"Grand Theft Auto V", "PlayStation 4", "", "Grand Theft Auto 5 PS4 complete", "3000", false, bucketCIB},
		{"Mario Kart 64", "Nintendo 64", "", "Mario Kart Nintendo 64 cartridge", "3000", false, bucketLoose},
		{"Final Fantasy VII", "PlayStation", "", "Final Fantasy VII 3 discs PS1 CIB", "3000", false, bucketCIB},
		{"The Legend of Zelda: Breath of the Wild", "Nintendo Switch", "", "Zelda Breath of the Wild Switch cartridge only", "3000", false, bucketLoose},
		{"Pokémon Red Version", "Game Boy", "", "Pokemon Red Nintendo Gameboy cartridge", "3000", false, bucketLoose},
		{"Pokémon Red Version", "Game Boy", "", "Pokemon Blue Version Gameboy cartridge", "3000", false, none},
		{"Super Mario Bros.", "Nintendo Entertainment System", "", "Mario Bros NES cart", "3000", false, none},
		// editions
		{"Bioshock Infinite", "PlayStation 3", "", "Bioshock Infinite Collector's Edition PS3 CIB", "3000", false, none},
		{"Bioshock Infinite Collector's Edition", "PlayStation 3", "", "Bioshock Infinite Collectors Edition PS3 CIB", "3000", false, bucketCIB},
		{"Bioshock Infinite Collector's Edition", "PlayStation 3", "", "Bioshock Infinite PS3 CIB", "3000", false, none},
		{"The Last of Us Firefly Edition", "PlayStation 3", "", "The Last of Us Firefly Edition PS3 CIB", "3000", false, bucketCIB},
		{"The Last of Us Firefly Edition", "PlayStation 3", "", "The Last of Us Firefly Edition PS3 CIB signed", "3000", false, none},
		{"The Last of Us Firefly Edition", "PlayStation 3", "", "The Last of Us Firefly Edition PS3 CIB unsigned", "3000", false, bucketCIB},
		{"Fallout 3: Game of the Year Edition", "Xbox 360", "", "Fallout 3 GOTY Xbox 360 complete", "3000", false, bucketCIB},
		{"Fallout 3: Game of the Year Edition", "Xbox 360", "", "Fallout 3 Xbox 360 complete", "3000", false, none},
		{"Pokémon Yellow Version: Special Pikachu Edition", "Game Boy", "", "Pokemon Yellow Version Gameboy cart", "3000", false, bucketLoose},
		{"The Witcher 3: Complete Edition", "PlayStation 4", "", "Witcher 3 Complete Edition PS4", "3000", false, bucketUnlabelled},
		{"The Witcher 3: Complete Edition", "PlayStation 4", "", "The Witcher 3 PS4 complete", "3000", false, none},
		{"Celeste", "Nintendo Switch", "", "Celeste Limited Run Games Switch CIB", "3000", false, bucketCIB},
		{"Celeste", "Nintendo Switch", "", "Celeste steel book Switch CIB", "3000", false, none},
		{"Halo 3", "Xbox 360", "", "Halo 3 Xbox 360 Sealed WATA 9.4", "1000", false, none},
		// region
		{"Okami", "PlayStation 2", "", "Okami PS2 PAL CIB", "3000", false, none},
		{"Okami", "PlayStation 2", "eu", "Okami PS2 PAL CIB", "3000", false, bucketCIB},
		{"Okami", "PlayStation 2", "jp", "Okami PS2 CIB", "3000", false, none},
		{"Yoshi's Crafted World", "Nintendo Switch", "", "Yoshi's Crafted World", "3000", false, none},
		// condition
		{"Yoshi's Crafted World", "Nintendo Switch", "", "Yoshi’s Crafted World Nintendo Switch game and case", "3000", false, bucketCIB},
		{"New Super Mario Bros.", "Nintendo DS", "", "New Super Mario Bros. Nintendo DS", "3000", false, bucketUnlabelled},
		{"Okami", "PlayStation 2", "", "Okami PS2 brand new", "1000", false, bucketNew},
		{"Okami", "PlayStation 2", "", "Okami PS2 disc only", "1000", false, none},
		{"Okami", "PlayStation 2", "", "Okami PS2 CIB", "1500", false, bucketCIB},
		{"Okami", "PlayStation 2", "", "Okami PS2 CIB", "7000", false, none},
		{"Demon's Souls", "PlayStation 3", "", "Demons Souls PS3 complete", "3000", false, bucketCIB},
	} {
		got, ok := newTarget(tc.title, tc.platform, tc.region).classify(listing{Title: tc.listing, ConditionID: tc.cond}, tc.byBarcode)
		if !ok {
			got = none
		}
		if got != tc.want {
			t.Errorf("%s [%s %s]: %q = %d, want %d", tc.title, tc.platform, tc.region, tc.listing, got, tc.want)
		}
	}
	if _, ok := newTarget("Okami", "PlayStation 2", "").classify(listing{Title: "Okami PS2 CIB", Variations: true}, false); ok {
		t.Error("multi-item listing accepted")
	}
}

func TestEditionField(t *testing.T) {
	const zelda, sw2 = "The Legend of Zelda: Ocarina of Time", "Nintendo Switch 2"
	for _, tc := range []struct {
		title, platform, region, edition, listing string
		want                                      bool
	}{
		{zelda, sw2, "us", "", "Zelda Ocarina of Time Nintendo Switch 2 CIB", true},
		{zelda, sw2, "us", "", "Zelda Ocarina of Time Switch 2 Foil Cover CIB", false},
		{zelda, sw2, "us", "Gold foil case", "Zelda Ocarina of Time Switch 2 Foil Cover Edition CIB", true},
		{zelda, sw2, "us", "Gold foil case", "Zelda Ocarina of Time Nintendo Switch 2 CIB", false},
		{"Bloodborne", "PlayStation 4", "eu", "Game of the Year Edition", "Bloodborne GOTY PS4 PAL CIB", true},
		{"Bloodborne", "PlayStation 4", "eu", "Game of the Year Edition", "Bloodborne PS4 PAL CIB", false},
		{"Bloodborne", "PlayStation 4", "us", "", "Bloodborne GOTY PS4 CIB", false},
		{"Bioshock Infinite", "PlayStation 3", "us", "Collector's Edition", "Bioshock Infinite Collectors Edition PS3 CIB", true},
		{"Breath of the Wild", "Nintendo Switch", "us", "Master Edition", "Breath of the Wild Master Edition Switch CIB", true},
		{"Breath of the Wild", "Nintendo Switch", "us", "Master Edition", "Breath of the Wild Special Edition Switch CIB", false},
		{"Celeste", "Nintendo Switch", "us", "Limited Run Games", "Celeste Limited Run Games Switch CIB", true},
		{"Tetris", "Game Boy", "us", "Gold", "Tetris Gameboy boxed", false},
	} {
		tg := newTarget(tc.title, tc.platform, tc.region)
		tg.addEdition(tc.edition)
		if _, ok := tg.classify(listing{Title: tc.listing, ConditionID: "3000"}, false); ok != tc.want {
			t.Errorf("%s [%s]: %q = %v, want %v", tc.title, tc.edition, tc.listing, ok, tc.want)
		}
	}
	tg := newTarget(zelda, sw2, "us")
	tg.addEdition("Gold foil case")
	if q := tg.query("Ocarina of Time", sw2); q != "Ocarina of Time Nintendo Switch 2 foil" {
		t.Errorf("query %q", q)
	}
}

func TestMarketPrice(t *testing.T) {
	wantPrice(t, "two", marketPrice([]int{1000, 1100}), 0)
	wantPrice(t, "outliers", marketPrice([]int{100, 1000, 1100, 1200, 9900}), 1050)
	wantPrice(t, "too few after outliers", marketPrice([]int{1000, 1100, 9900}), 0)
}

func TestOneSellerCannotSetThePrice(t *testing.T) {
	mk := func(seller string, cents int) match {
		return match{listing{Seller: seller, Cents: cents}, bucketCIB}
	}
	p := priceBuckets([]match{mk("a", 100000), mk("a", 100000), mk("a", 99900)})
	wantPrice(t, "one seller", p.CIB, 0)
	p = priceBuckets([]match{mk("a", 100000), mk("a", 100000), mk("a", 100000), mk("a", 100000), mk("b", 3500), mk("c", 3700), mk("d", 4000)})
	wantPrice(t, "others", p.CIB, 3600)
}

func TestUnlabelledCountsAsLooseOnlyWhenNeeded(t *testing.T) {
	mk := func(b bucket, cents ...int) (out []match) {
		for _, c := range cents {
			out = append(out, match{listing{Cents: c}, b})
		}
		return out
	}
	p := priceBuckets(append(mk(bucketLoose, 1000, 1100, 1200), mk(bucketUnlabelled, 2000, 2100, 2200)...))
	wantPrice(t, "labelled", p.Loose, 1050)
	p = priceBuckets(append(mk(bucketLoose, 1000), mk(bucketUnlabelled, 1500, 1600)...))
	wantPrice(t, "fallback", p.Loose, 1250)
}

func TestMedianAveragesEvenCounts(t *testing.T) {
	got := medianPtr([]int{4000, 99900})
	if got == nil || *got != 51950 {
		t.Fatalf("%v", got)
	}
	got = medianPtr([]int{1900})
	if got == nil || *got != 1900 {
		t.Fatalf("%v", got)
	}
	if medianPtr(nil) != nil {
		t.Fatal("empty")
	}
}

func TestParseUSDCents(t *testing.T) {
	cents, ok := parseUSDCents("24.99", "USD")
	if !ok || cents != 2499 {
		t.Fatalf("%d %v", cents, ok)
	}
	if _, ok := parseUSDCents("10.00", "EUR"); ok {
		t.Fatal("eur")
	}
}

func TestLowerQuartile(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want int
	}{
		{[]int{1900}, 1900},
		{[]int{3000, 1000, 2000}, 1500},
		{[]int{1000, 2000, 3000, 4000, 5000}, 2000},
		{[]int{1000, 2000, 3000, 4000}, 1750},
	} {
		if got := lowerQuartilePtr(c.in); got == nil || *got != c.want {
			t.Errorf("lowerQuartilePtr(%v) = %v, want %d", c.in, got, c.want)
		}
	}
	if lowerQuartilePtr(nil) != nil {
		t.Error("want nil for no prices")
	}
}
