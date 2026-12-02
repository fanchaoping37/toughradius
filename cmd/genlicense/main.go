// Command genlicense signs an offline commercial license for the vendor.
// It must be run with the vendor signing key outside the deployed product;
// the product itself only verifies signatures and never holds this key.
//
// Usage:
//
//	genlicense -key <vendor-key> -customer "Acme" -features "*,core" \
//	    -max-nodes 5 -issued <unix> -expires <unix> -id "ACME-2026-001"
//
// It prints the canonical payload and signature to paste into the product's
// POST /api/v1/system/license endpoint.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/talkincode/toughradius/v9/internal/license"
)

func main() {
	key := flag.String("key", "", "vendor signing key (TOUGHRADIUS_LICENSE_KEY equivalent)")
	customer := flag.String("customer", "", "customer name")
	features := flag.String("features", "", "comma separated features; empty or * means all")
	maxNodes := flag.Int("max-nodes", 0, "maximum node count; 0 means unlimited")
	issued := flag.Int64("issued", 0, "issued-at unix seconds; 0 means now")
	expires := flag.Int64("expires", 0, "expiry unix seconds; 0 means no expiry")
	id := flag.String("id", "", "license key identifier")
	days := flag.Int64("days", 0, "validity days from now; overrides -expires when positive")
	flag.Parse()

	if strings.TrimSpace(*key) == "" || strings.TrimSpace(*customer) == "" {
		fmt.Fprintln(os.Stderr, "-key and -customer are required")
		os.Exit(2)
	}
	now := time.Now().Unix()
	issuedAt := *issued
	if issuedAt == 0 {
		issuedAt = now
	}
	expiresAt := *expires
	if *days > 0 {
		expiresAt = issuedAt + *days*86400
	}
	p := license.Payload{
		Customer: *customer, MaxNodes: *maxNodes,
		IssuedAt: issuedAt, ExpiresAt: expiresAt,
	}
	for _, f := range strings.Split(*features, ",") {
		if f = strings.TrimSpace(f); f != "" {
			p.Features = append(p.Features, f)
		}
	}
	payload, err := license.PayloadJSON(p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "payload:", err)
		os.Exit(1)
	}
	sig, err := license.Sign(*key, p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sign:", err)
		os.Exit(1)
	}
	fmt.Printf("license_key: %s\npayload: %s\nsignature: %s\n", *id, payload, sig)
}
