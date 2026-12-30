// Command gen-api regenerates api/openapi/openapi.json from the compiled route
// table, which is the only source of truth for the documented API. Run
// `go run ./cmd/gen-api` after any route change and commit the result.
//
// For assembled edition builds (dragzer/build), pass explicit paths:
//
//	go run ./cmd/gen-api -out /tmp/openapi.json
//	go run ./cmd/gen-api -edition full -golden-dir ../build/website/openapi -update-golden
//	go run ./cmd/gen-api -edition full -golden-dir ../build/website/openapi
//
// The last form compares the generated document with the golden file and exits
// non-zero on drift; it never writes into the system tree's api/openapi path.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"dragz-admin/server/internal/kernel"
	"dragz-admin/server/plugins/all"
)

func main() {
	out := flag.String("o", "api/openapi/openapi.json", "output file path")
	outExplicit := flag.String("out", "", "explicit output file path (overrides -o)")
	goldenDir := flag.String("golden-dir", "", "build repo website/openapi directory")
	updateGolden := flag.Bool("update-golden", false, "with -golden-dir: write the generated document into the golden directory")
	edition := flag.String("edition", "full", "edition name used for the golden file name (<edition>.json)")
	flag.Parse()

	registry, err := kernel.Build(all.All())
	if err != nil {
		log.Fatalf("build registry: %v", err)
	}

	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "dragz admin api",
			"version":     "generated",
			"description": "GENERATED FILE — do not edit. Source of truth: backend plugin registry (go run ./cmd/gen-api).",
		},
		"paths": buildPaths(registry),
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		log.Fatalf("marshal: %v", err)
	}
	data = append(data, '\n')

	if dir := strings.TrimSpace(*goldenDir); dir != "" {
		target := filepath.Join(dir, strings.TrimSpace(*edition)+".json")
		if *updateGolden {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				log.Fatalf("mkdir %s: %v", dir, err)
			}
			if err := os.WriteFile(target, data, 0o644); err != nil {
				log.Fatalf("write %s: %v", target, err)
			}
			fmt.Printf("gen-api: updated golden %s (%d paths)\n", target, len(doc["paths"].(map[string]any)))
			return
		}
		want, err := os.ReadFile(target)
		if err != nil {
			log.Fatalf("read golden %s: %v (run with -update-golden in the build repo)", target, err)
		}
		if !bytes.Equal(want, data) {
			log.Fatalf("openapi golden drift for edition %s: %s differs from generated output", *edition, target)
		}
		fmt.Printf("gen-api: %s matches golden (%d paths)\n", target, len(doc["paths"].(map[string]any)))
		return
	}

	target := *out
	if strings.TrimSpace(*outExplicit) != "" {
		target = *outExplicit
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil && filepath.Dir(target) != "." {
		log.Fatalf("mkdir for %s: %v", target, err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		log.Fatalf("write %s: %v", target, err)
	}
	fmt.Printf("gen-api: wrote %s (%d paths)\n", target, len(doc["paths"].(map[string]any)))
}

func buildPaths(registry *kernel.Registry) map[string]any {
	paths := map[string]any{}
	for _, bound := range registry.Routes() {
		route := bound.Route
		item, _ := paths[route.Path].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths[route.Path] = item
		}
		method := strings.ToLower(route.Method)
		operation := map[string]any{
			"operationId": operationID(route.Method, route.Path),
			"tags":        []string{bound.PluginID},
			"responses": map[string]any{
				"200": map[string]any{"description": "OK"},
			},
		}
		if !route.Public {
			operation["security"] = []map[string]any{{"bearerAuth": []string{}}}
		}
		item[method] = operation
	}
	return paths
}

func operationID(method, path string) string {
	id := strings.ToLower(method)
	for _, segment := range strings.Split(strings.Trim(path, "/"), "/") {
		segment = strings.Trim(segment, "{}")
		segment = strings.ReplaceAll(segment, ":", "_")
		if segment == "" {
			continue
		}
		id += "_" + segment
	}
	return id
}
