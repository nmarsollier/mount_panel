//go:build ignore

// catalog_gen generates the reduced OpenNGC catalog (catalog.csv) embedded by
// catalog.go. It reads the official OpenNGC database files and writes one line
// per object with valid J2000 coordinates:
//
//	<ra_deg>;<dec_deg>;<primary>|<alias>|<alias>|...
//
// Run from this directory:
//
//	go run catalog_gen.go -ngc /path/to/NGC.csv -addendum /path/to/addendum.csv
//
// OpenNGC (https://github.com/mattiaverga/OpenNGC) is distributed under the
// Creative Commons Attribution-ShareAlike 4.0 (CC BY-SA 4.0) license; the
// reduced catalog is a derivative work under the same license.
package main

import (
	"bufio"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

const (
	colName        = 0
	colType        = 1
	colRA          = 2
	colDec         = 3
	colM           = 23
	colNGC         = 24
	colIC          = 25
	colIdentifiers = 27
	colCommon      = 28
)

type entry struct {
	raDeg  float64
	decDeg float64
	names  []string // primary first, then aliases/common names
}

func main() {
	ngcPath := flag.String("ngc", "database_files/NGC.csv", "path to OpenNGC NGC.csv")
	addPath := flag.String("addendum", "database_files/addendum.csv", "path to OpenNGC addendum.csv")
	outPath := flag.String("out", "catalog.csv", "output reduced catalog path")
	flag.Parse()

	var entries []entry
	for _, p := range []string{*ngcPath, *addPath} {
		es, err := readCatalog(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", p, err)
			os.Exit(1)
		}
		entries = append(entries, es...)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].names[0] < entries[j].names[0] })

	f, err := os.Create(*outPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "# Derived from OpenNGC (https://github.com/mattiaverga/OpenNGC), CC BY-SA 4.0.")
	fmt.Fprintln(w, "# Copyright (c) Mattia Verga and OpenNGC contributors.")
	for _, e := range entries {
		ra := strconv.FormatFloat(e.raDeg, 'f', 6, 64)
		dec := strconv.FormatFloat(e.decDeg, 'f', 6, 64)
		fmt.Fprintf(w, "%s;%s;%s\n", ra, dec, strings.Join(e.names, "|"))
	}
	if err := w.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %d entries to %s\n", len(entries), *outPath)
}

func readCatalog(path string) ([]entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = ';'
	r.FieldsPerRecord = -1
	if _, err := r.Read(); err != nil { // skip header
		return nil, err
	}

	var out []entry
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(rec) <= colCommon {
			continue
		}
		if rec[colType] == "NonEx" {
			continue
		}
		raDeg, decDeg, ok := parseCoords(rec[colRA], rec[colDec])
		if !ok {
			continue
		}
		names := collectNames(rec)
		if len(names) == 0 {
			continue
		}
		out = append(out, entry{raDeg: raDeg, decDeg: decDeg, names: names})
	}
	return out, nil
}

func collectNames(rec []string) []string {
	var names []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			names = append(names, s)
		}
	}

	add(rec[colName])
	for _, m := range strings.Split(rec[colM], ",") {
		if t := strings.TrimSpace(m); t != "" {
			add("M" + t)
		}
	}
	for _, n := range strings.Split(rec[colNGC], ",") {
		if t := strings.TrimSpace(n); t != "" {
			add("NGC" + t)
		}
	}
	for _, i := range strings.Split(rec[colIC], ",") {
		if t := strings.TrimSpace(i); t != "" {
			add("IC" + t)
		}
	}
	for _, id := range strings.Split(rec[colIdentifiers], ",") {
		add(id)
	}
	for _, cn := range strings.Split(rec[colCommon], ",") {
		add(cn)
	}
	return names
}

func parseCoords(ra, dec string) (raDeg, decDeg float64, ok bool) {
	raHours, ok := parseSexagesimal(ra, false)
	if !ok {
		return 0, 0, false
	}
	decDeg, ok = parseSexagesimal(dec, true)
	if !ok {
		return 0, 0, false
	}
	return raHours * 15, decDeg, true
}

func parseSexagesimal(s string, signed bool) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	neg := false
	if signed && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, false
	}
	d, err1 := strconv.ParseFloat(parts[0], 64)
	m, err2 := strconv.ParseFloat(parts[1], 64)
	sec, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	v := d + m/60 + sec/3600
	if neg {
		v = -v
	}
	return v, true
}
