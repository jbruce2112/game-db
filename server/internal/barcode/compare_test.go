package barcode

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMismatch(t *testing.T) {
	for _, c := range []struct{ title, platform, product, want string }{
		{"Haze", "PlayStation 3", "Haze - PlayStation 3", ""},
		{"Dark Souls: Remastered", "PlayStation 4", "Dark Souls Remastered - PlayStation 4", ""},
		{"Metal Gear Solid V: Ground Zeroes", "PlayStation 4", "Metal Gear Solid V Ground Zeroes (Playstation 4)", ""},
		{"Shin Megami Tensei III Nocturne HD Remaster", "PlayStation 4", "Shin Megami Tensei III: Nocturne HD Remaster  Atlus  PlayStation 4  [Physical]  730865220366", ""},
		{"Crisis Core: Final Fantasy VII Reunion", "PlayStation 5", "Crisis Core FF7 Reunion PS5", ""},
		{"New Pokemon Snap", "Nintendo Switch", "New Pokémon Snap - Nintendo Switch", ""},
		{"Silent Hill 2", "PlayStation 5", "Konami Silent Hill II PS5 2024", ""},
		{"Sonic's Ultimate Genesis Collection", "PlayStation 3", "Sonics Ultimate Genesis Collection PS3", ""},
		{"Portal 2", "PlayStation 3", "Portal 2 - Xbox 360", OtherPlatform},
		{"Persona 5", "PlayStation 4", "Persona 3 Reload - PlayStation 4", OtherTitle},
		{"Red Dead Redemption", "PlayStation 4", "Red Dead Redemption 2 PS4", OtherTitle},
		{"Haze", "PlayStation 3", "Uncharted Drake's Fortune PlayStation 3", OtherTitle},
		// Sellers name the console loosely.
		{"Ico", "PlayStation 2", "Ico Sony PlayStation", ""},
		{"Mario Kart World", "Nintendo Switch 2", "Mario Kart World - Nintendo Switch", ""},
		{"Mario Kart 8 Deluxe", "Nintendo Switch", "Mario Kart 8 Deluxe - Nintendo Switch 2", OtherPlatform},
		{"Castle of Illusion", "Genesis / Mega Drive", "Castle of Illusion Sega Mega Drive", ""},
		// Too vague to tell.
		{"Persona 5", "PlayStation 4", "ペルソナ5 PS4", ""},
		{"Persona 5", "PlayStation 4", "PlayStation 4", ""},
		{"Persona 5", "PlayStation 4", "", ""},
	} {
		if got := Mismatch(c.title, c.platform, c.product); got != c.want {
			t.Errorf("%s (%s) vs %q: got %q want %q", c.title, c.platform, c.product, got, c.want)
		}
	}
}

func TestRegionNamed(t *testing.T) {
	for in, want := range map[string]string{
		"Bloodborne PS4 (PAL)":            "eu",
		"Persona 5 Japanese Version PS4":  "jp",
		"Bloodborne - PlayStation 4":      "",
		"The Last of Us Remastered (PS4)": "",
	} {
		if got := RegionNamed(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestCheckReadsQuotaAndSkipsGoUPC(t *testing.T) {
	status, body := 200, `{"items":[{"title":"Haze - PlayStation 3"}]}`
	reset := "1798500000"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/upc":
			w.Header().Set("X-RateLimit-Remaining", "12")
			w.Header().Set("X-RateLimit-Reset", reset)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		case "/goupc":
			t.Error("Go-UPC must not be asked by the background pass")
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	a, b, c := UPCItemDBURL, OpenProductsURL, GoUPCURL
	defer func() { UPCItemDBURL, OpenProductsURL, GoUPCURL = a, b, c }()
	UPCItemDBURL, OpenProductsURL, GoUPCURL = srv.URL+"/upc", srv.URL+"/opf", srv.URL+"/goupc"

	got, err := Check(context.Background(), srv.Client(), "008888343851")
	if err != nil || got.Product.Title != "Haze - PlayStation 3" || got.Remaining != 12 || !got.Reset.Equal(time.Unix(1798500000, 0)) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, status = range []int{404, 400} {
		if got, err = Check(context.Background(), srv.Client(), "008888343851"); err != nil || got.Product.Title != "" {
			t.Fatalf("%d: %+v %v", status, got, err)
		}
	}
	status = 429
	var limited *RateLimitError
	if _, err = Check(context.Background(), srv.Client(), "008888343851"); !errors.As(err, &limited) || !limited.Until.Equal(time.Unix(1798500000, 0)) {
		t.Fatalf("%v", err)
	}
	status = 500
	if _, err = Check(context.Background(), srv.Client(), "008888343851"); err == nil {
		t.Fatal("an outage must not count as a miss")
	}
}
