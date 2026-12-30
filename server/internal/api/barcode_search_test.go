package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"game-db/internal/barcode"
	"game-db/internal/store"
)

const (
	botwJSON  = `{"id":1,"name":"The Legend of Zelda: Breath of the Wild - Nintendo Switch 2 Edition","platforms":[{"id":508,"name":"Nintendo Switch 2"}]}`
	totkJSON  = `{"id":2,"name":"The Legend of Zelda: Tears of the Kingdom","platforms":[{"id":130,"name":"Nintendo Switch"}]}`
	ootJSON   = `{"id":3,"name":"The Legend of Zelda: Ocarina of Time","platforms":[{"id":508,"name":"Nintendo Switch 2"}]}`
	oot64JSON = `{"id":4,"name":"The Legend of Zelda: Ocarina of Time","platforms":[{"id":4,"name":"Nintendo 64"}]}`
	nesJSON   = `{"id":5,"name":"The Legend of Zelda","platforms":[{"id":18,"name":"Nintendo Entertainment System"}]}`
)

// scan returns the games offered for a product title, and the number of searches.
func scan(t *testing.T, product string, igdbReply func(query string) string) ([]int64, int) {
	t.Helper()
	h := testHandler(t)
	if err := h.store.UpsertPlatforms(context.Background(), []store.Platform{
		{ID: 508, Name: "Nintendo Switch 2"}, {ID: 130, Name: "Nintendo Switch"},
	}); err != nil {
		t.Fatal(err)
	}
	searches := 0
	useIGDB(h, func(r *http.Request) (int, string) {
		if !strings.HasSuffix(r.URL.Path, "/games") {
			return 200, `[]`
		}
		searches++
		raw, _ := io.ReadAll(r.Body)
		return 200, igdbReply(string(raw))
	})
	h.productLookup = func(context.Context, []string) (barcode.Product, error) {
		return barcode.Product{Title: product, Source: "upcitemdb"}, nil
	}
	srv := httptest.NewServer(h.Router())
	defer srv.Close()
	status, raw := request(t, srv, loginToken(t, srv.Client(), srv.URL), "GET", "/v1/search/barcode?q=045496590376", "")
	if status != 200 {
		t.Fatalf("%d %s", status, raw)
	}
	var out barcodeSearchResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, g := range out.Games {
		ids = append(ids, g.ID)
	}
	return ids, searches
}

func TestScanSearchesPastPoorMatches(t *testing.T) {
	// The full title only finds other Zelda games; a shorter one finds the right one.
	ids, _ := scan(t, "The Legend of Zelda: Ocarina of Time Gold Foil - Nintendo Switch 2", func(q string) string {
		if strings.Contains(q, "Foil") || strings.Contains(q, "Gold") {
			return "[" + botwJSON + "," + totkJSON + "]"
		}
		return "[" + ootJSON + "]"
	})
	if len(ids) != 3 || ids[0] != 3 {
		t.Fatalf("offered %v", ids)
	}
}

func TestScanWithVagueTitleAsksForItsConsole(t *testing.T) {
	ids, _ := scan(t, "The Legend of Zelda - Nintendo Switch 2", func(q string) string {
		if strings.Contains(q, "(508)") {
			return "[" + botwJSON + "," + ootJSON + "]"
		}
		return "[" + nesJSON + "]"
	})
	if len(ids) == 0 || ids[0] == 5 {
		t.Fatalf("offered %v", ids)
	}
	found := false
	for _, id := range ids {
		found = found || id == 3
	}
	if !found {
		t.Fatalf("offered %v", ids)
	}
}

func TestScanPrefersTheReleaseOnItsConsole(t *testing.T) {
	ids, n := scan(t, "The Legend of Zelda: Ocarina of Time - Nintendo Switch 2", func(q string) string {
		if strings.Contains(q, "(508)") {
			return "[" + ootJSON + "]"
		}
		return "[" + oot64JSON + "," + ootJSON + "]"
	})
	if len(ids) == 0 || ids[0] != 3 || n != 1 {
		t.Fatalf("offered %v after %d searches", ids, n)
	}
}

func TestScanOffersTheGameWhenItsConsoleIsNotListed(t *testing.T) {
	ids, n := scan(t, "The Legend of Zelda: Ocarina of Time - Nintendo Switch 2", func(q string) string {
		if strings.Contains(q, "(508)") {
			return "[" + botwJSON + "]"
		}
		return "[" + oot64JSON + "]"
	})
	if len(ids) != 2 || ids[0] != 4 || n != 2 {
		t.Fatalf("offered %v after %d searches", ids, n)
	}
}

func TestScanOfOcarinaOfTime(t *testing.T) {
	// What barcode 045496906788 returned. With "Nintendo™" in the search, IGDB
	// only found names that contain "Nintendo".
	ids, _ := scan(t, "Nintendo™ The Legend of Zelda: Ocarina of Time - Nintendo Switch 2", func(q string) string {
		switch {
		case strings.Contains(q, `search "Nintendo`):
			return "[" + botwJSON + "]"
		case strings.Contains(q, "Ocarina of Time"):
			return "[" + oot64JSON + "," + ootJSON + "]"
		}
		return "[]"
	})
	if len(ids) != 2 || ids[0] != 3 {
		t.Fatalf("offered %v", ids)
	}
}

func TestScanWithUnknownPublisherInFront(t *testing.T) {
	ids, n := scan(t, "Acme The Legend of Zelda: Ocarina of Time - Nintendo Switch 2", func(q string) string {
		if strings.Contains(q, "Acme") {
			return "[]"
		}
		return "[" + ootJSON + "]"
	})
	if len(ids) != 1 || ids[0] != 3 || n != 3 {
		t.Fatalf("offered %v after %d searches", ids, n)
	}
}
