// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package main

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// repo is a yum repository that is read through its metadata, so no dnf is needed on the build host.
type repo struct {
	name string
	url  string
	pkgs []rpmPackage
}

type rpmPackage struct {
	Name    string `xml:"name"`
	Arch    string `xml:"arch"`
	Version struct {
		Epoch string `xml:"epoch,attr"`
		Ver   string `xml:"ver,attr"`
		Rel   string `xml:"rel,attr"`
	} `xml:"version"`
	Checksum struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"` //nolint:tagliatelle
	} `xml:"checksum"`
	Location struct {
		Href string `xml:"href,attr"`
	} `xml:"location"`
}

type repomd struct {
	Data []struct {
		Type     string `xml:"type,attr"`
		Location struct {
			Href string `xml:"href,attr"`
		} `xml:"location"`
	} `xml:"data"`
}

type primary struct {
	Packages []rpmPackage `xml:"package"`
}

func httpGet(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request for %s: %w", url, err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("fetching %s: %s", url, resp.Status)
	}

	return resp.Body, nil
}

// load reads the package list of the repository.
func (r *repo) load(ctx context.Context) error {
	body, err := httpGet(ctx, r.url+"repodata/repomd.xml")
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck

	var md repomd
	err = xml.NewDecoder(body).Decode(&md)
	if err != nil {
		return fmt.Errorf("parsing the metadata index of %s: %w", r.name, err)
	}

	var href string
	for _, d := range md.Data {
		if d.Type == "primary" {
			href = d.Location.Href
		}
	}

	if !strings.HasSuffix(href, ".xml.gz") {
		return fmt.Errorf("repository %s has no gzipped primary metadata", r.name)
	}

	data, err := httpGet(ctx, r.url+href)
	if err != nil {
		return err
	}
	defer data.Close() //nolint:errcheck

	gz, err := gzip.NewReader(data)
	if err != nil {
		return fmt.Errorf("reading the package list of %s: %w", r.name, err)
	}
	defer gz.Close() //nolint:errcheck

	var p primary
	err = xml.NewDecoder(gz).Decode(&p)
	if err != nil {
		return fmt.Errorf("parsing the package list of %s: %w", r.name, err)
	}

	r.pkgs = p.Packages

	return nil
}

// find returns the newest package with the name for the architecture. A pinned version, if set, must match exactly.
func (r *repo) find(name, arch, version string) (rpmPackage, bool) {
	var best rpmPackage
	found := false

	for _, p := range r.pkgs {
		if p.Name != name || (p.Arch != arch && p.Arch != "noarch") {
			continue
		}

		if version != "" && p.Version.Ver != version {
			continue
		}

		if !found || compareVersions(p, best) > 0 {
			best, found = p, true
		}
	}

	return best, found
}

func compareVersions(a, b rpmPackage) int {
	ea, _ := strconv.Atoi(a.Version.Epoch)
	eb, _ := strconv.Atoi(b.Version.Epoch)

	switch {
	case ea != eb:
		return ea - eb
	case a.Version.Ver != b.Version.Ver:
		return rpmVerCmp(a.Version.Ver, b.Version.Ver)
	default:
		return rpmVerCmp(a.Version.Rel, b.Version.Rel)
	}
}

// rpmVerCmp is rpm's version comparison: runs of digits compare as numbers, runs of letters as text, a number beats text.
func rpmVerCmp(a, b string) int {
	for a != "" || b != "" {
		a, b = strings.TrimLeftFunc(a, notAlnum), strings.TrimLeftFunc(b, notAlnum)
		if a == "" || b == "" {
			break
		}

		isNum := unicode.IsDigit(rune(a[0]))
		pred := unicode.IsLetter
		if isNum {
			pred = unicode.IsDigit
		}

		sa, ra := splitRun(a, pred)
		sb, rb := splitRun(b, pred)

		if sb == "" {
			if isNum {
				return 1
			}
			return -1
		}

		if isNum {
			sa, sb = strings.TrimLeft(sa, "0"), strings.TrimLeft(sb, "0")
			if len(sa) != len(sb) {
				return len(sa) - len(sb)
			}
		}

		if c := strings.Compare(sa, sb); c != 0 {
			return c
		}

		a, b = ra, rb
	}

	switch {
	case a == "" && b == "":
		return 0
	case a == "":
		return -1
	default:
		return 1
	}
}

func notAlnum(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

func splitRun(s string, pred func(rune) bool) (string, string) {
	i := 0
	for i < len(s) && pred(rune(s[i])) {
		i++
	}

	return s[:i], s[i:]
}

// download fetches the package into the cache, or reuses a cached copy with the right checksum, and returns its path.
func (r *repo) download(ctx context.Context, p rpmPackage, cache string) (string, error) {
	if p.Checksum.Type != "sha256" {
		return "", fmt.Errorf("package %s has a %s checksum, only sha256 is supported", p.Name, p.Checksum.Type)
	}

	file := filepath.Join(cache, path.Base(p.Location.Href))
	want := strings.TrimSpace(p.Checksum.Value)

	got, err := fileSum(file)
	if err == nil && got == want {
		return file, nil
	}

	logf("Downloading %s", path.Base(p.Location.Href))

	body, err := httpGet(ctx, r.url+p.Location.Href)
	if err != nil {
		return "", err
	}
	defer body.Close() //nolint:errcheck

	out, err := os.CreateTemp(cache, ".download-*")
	if err != nil {
		return "", fmt.Errorf("creating a download file: %w", err)
	}
	defer os.Remove(out.Name()) //nolint:errcheck

	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), body)
	if err != nil {
		_ = out.Close()
		return "", fmt.Errorf("downloading %s: %w", p.Name, err)
	}

	err = out.Close()
	if err != nil {
		return "", fmt.Errorf("closing the download of %s: %w", p.Name, err)
	}

	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return "", fmt.Errorf("package %s has checksum %s, the repository lists %s", p.Name, got, want)
	}

	err = os.Rename(out.Name(), file)
	if err != nil {
		return "", fmt.Errorf("storing %s: %w", p.Name, err)
	}

	return file, nil
}

func fileSum(file string) (string, error) {
	f, err := os.Open(file) //nolint:gosec
	if err != nil {
		return "", errors.Join(err)
	}
	defer f.Close() //nolint:errcheck

	h := sha256.New()
	_, err = io.Copy(h, f)
	if err != nil {
		return "", errors.Join(err)
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}
