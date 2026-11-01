// Command openapi-validate checks that a generated OpenAPI document parses
// and declares the service's procedures; `make openapi-validate` runs it.
package main

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: openapi-validate <spec.yaml>")
		os.Exit(2)
	}
	if err := validate(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "openapi-validate:", err)
		os.Exit(1)
	}
	fmt.Println("openapi document valid:", os.Args[1])
}

func validate(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc struct {
		OpenAPI string                    `yaml:"openapi"`
		Info    struct{ Title string }    `yaml:"info"`
		Paths   map[string]map[string]any `yaml:"paths"`
	}
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.") {
		return fmt.Errorf("openapi version %q is not 3.x", doc.OpenAPI)
	}
	if doc.Info.Title == "" {
		return fmt.Errorf("info.title is empty")
	}
	for _, want := range []string{
		"/socialtrader.v1.MarketService/ListMarkets",
		"/socialtrader.v1.PoolService/GetPool",
		"/socialtrader.v1.TradingService/PrepareTx",
		"/socialtrader.v1.LinkService/LinkWallet",
	} {
		ops, ok := doc.Paths[want]
		if !ok || len(ops) == 0 {
			return fmt.Errorf("path %s missing", want)
		}
	}
	return nil
}
