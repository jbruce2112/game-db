package barcode

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// RateLimitError means the catalog refused a lookup because of its quota.
type RateLimitError struct {
	Until time.Time // zero when the catalog didn't say
}

func (e *RateLimitError) Error() string { return "barcode catalog rate-limited" }

// CheckResult is the answer to one unattended lookup.
type CheckResult struct {
	Product Product
	// Remaining is how many lookups the catalog still allows until Reset, or -1
	// when it didn't say.
	Remaining int
	Reset     time.Time
}

// Check looks up one code for an unattended pass over many. It leaves out
// Go-UPC, whose terms don't allow automated tools. An empty title with no error
// means that no catalog lists the code.
func Check(ctx context.Context, client *http.Client, code string) (CheckResult, error) {
	p, header, err := fetchUPCitemdb(ctx, client, code)
	if err != nil {
		return CheckResult{}, err
	}
	out := CheckResult{Product: p, Remaining: -1, Reset: quotaReset(header)}
	if n, err := strconv.Atoi(header.Get("X-RateLimit-Remaining")); err == nil {
		out.Remaining = n
	}
	if p.Title == "" {
		// Lists few games, so its being down isn't worth another UPCitemdb lookup.
		if p, err := lookupOpenProducts(ctx, client, code); err == nil {
			out.Product = p
		}
	}
	return out, ctx.Err()
}

func quotaReset(h http.Header) time.Time {
	sec, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil || sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}
