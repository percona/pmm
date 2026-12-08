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
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	extensionsImage = "percona/pmm-extensions"
	registryURL     = "https://registry-1.docker.io/v2/"
	authURL         = "https://auth.docker.io/token?service=registry.docker.io&scope=repository:" + extensionsImage + ":pull"
)

var manifestTypes = strings.Join([]string{
	"application/vnd.docker.distribution.manifest.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.index.v1+json",
}, ",")

type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Platform  struct {
		Architecture string `json:"architecture"`
		OS           string `json:"os"`
	} `json:"platform"`
}

type imageManifest struct {
	Layers    []descriptor `json:"layers"`
	Manifests []descriptor `json:"manifests"`
}

// registry is a minimal anonymous client of the Docker Hub registry API.
type registry struct {
	token string
}

func (r *registry) get(ctx context.Context, p, accept string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, registryURL+extensionsImage+"/"+p, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+r.token)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", p, err)
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("fetching %s: %s", p, resp.Status)
	}

	return resp.Body, nil
}

func (r *registry) manifest(ctx context.Context, ref string) (imageManifest, error) {
	var m imageManifest

	body, err := r.get(ctx, "manifests/"+ref, manifestTypes)
	if err != nil {
		return m, err
	}
	defer body.Close() //nolint:errcheck

	err = json.NewDecoder(body).Decode(&m)
	if err != nil {
		return m, fmt.Errorf("parsing the manifest of %s: %w", ref, err)
	}

	return m, nil
}

func (r *registry) login(ctx context.Context) error {
	body, err := httpGet(ctx, authURL)
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck

	var t struct {
		Token string `json:"token"`
	}

	err = json.NewDecoder(body).Decode(&t)
	if err != nil {
		return fmt.Errorf("parsing the registry token: %w", err)
	}

	if t.Token == "" {
		return errors.New("the registry returned no token")
	}
	r.token = t.Token

	return nil
}

// extensions stages the filesystem of the PMM Extensions image, which the installer runs in a chroot.
// The image holds a Python runtime and its own libraries, so it does not depend on the host distribution.
func (s *stager) extensions(ctx context.Context, tag string) error {
	var r registry

	err := r.login(ctx)
	if err != nil {
		return err
	}

	logf("Reading the manifest of %s:%s", extensionsImage, tag)

	m, err := r.manifest(ctx, tag)
	if err != nil {
		return fmt.Errorf("%w; set EXTENSIONS_TAG to a published tag such as 3, or to none to leave PMM Extensions out", err)
	}

	// A tag that points to several platforms lists them; the image is amd64 only.
	for _, d := range m.Manifests {
		if d.Platform.OS == "linux" && d.Platform.Architecture == "amd64" {
			m, err = r.manifest(ctx, d.Digest)
			if err != nil {
				return err
			}
			break
		}
	}

	// Whiteouts of later layers are not applied, so a multi-layer image is not supported.
	if len(m.Layers) != 1 {
		return fmt.Errorf("%s:%s has %d layers, only single-layer images are supported", extensionsImage, tag, len(m.Layers))
	}

	layer := m.Layers[0]
	wantSum := strings.TrimPrefix(layer.Digest, "sha256:")
	blob := filepath.Join(s.cache, "extensions-"+wantSum[:16]+".tar.gz")

	got, err := fileSum(blob)
	if err != nil || got != wantSum {
		logf("Downloading the %s layer", extensionsImage)

		err = r.download(ctx, layer.Digest, blob, wantSum)
		if err != nil {
			return err
		}
	}

	logf("Repacking the PMM Extensions filesystem")

	return repackLayer(blob, filepath.Join(s.out, "extensions.tar.gz"))
}

func (r *registry) download(ctx context.Context, digest, file, wantSum string) error {
	body, err := r.get(ctx, "blobs/"+digest, "")
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck

	tmp := file + ".part"

	out, err := os.Create(tmp) //nolint:gosec
	if err != nil {
		return fmt.Errorf("creating %s: %w", tmp, err)
	}
	defer out.Close() //nolint:errcheck

	h := sha256.New()

	_, err = io.Copy(io.MultiWriter(out, h), body)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", digest, err)
	}

	if got := hex.EncodeToString(h.Sum(nil)); got != wantSum {
		return fmt.Errorf("%s has checksum %s, the manifest lists %s", digest, got, wantSum)
	}

	err = out.Close()
	if err != nil {
		return fmt.Errorf("writing %s: %w", tmp, err)
	}

	return os.Rename(tmp, file) //nolint:wrapcheck
}

// skippedFromImage lists what the installer does not need: the pip wheels the image keeps after installing
// them, and the device and kernel directories the chroot mounts itself.
func skippedFromImage(name string) bool {
	top, _, _ := strings.Cut(strings.TrimPrefix(path.Clean("/"+name), "/"), "/")

	switch top {
	case "wheels", "dev", "proc", "sys":
		return true
	default:
		return false
	}
}

func repackLayer(layer, tarball string) error {
	in, err := os.Open(layer) //nolint:gosec
	if err != nil {
		return fmt.Errorf("opening %s: %w", layer, err)
	}
	defer in.Close() //nolint:errcheck

	gzIn, err := gzip.NewReader(in)
	if err != nil {
		return fmt.Errorf("reading %s: %w", layer, err)
	}
	defer gzIn.Close() //nolint:errcheck

	out, err := os.Create(tarball) //nolint:gosec
	if err != nil {
		return fmt.Errorf("creating %s: %w", tarball, err)
	}
	defer out.Close() //nolint:errcheck

	gzOut := gzip.NewWriter(out)
	tw := tar.NewWriter(gzOut)
	tr := tar.NewReader(gzIn)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("reading %s: %w", layer, err)
		}

		if skippedFromImage(hdr.Name) {
			continue
		}

		if strings.HasPrefix(path.Base(hdr.Name), ".wh.") {
			return fmt.Errorf("the image layer has the whiteout '%s', which is not supported", hdr.Name)
		}

		err = tw.WriteHeader(hdr)
		if err != nil {
			return fmt.Errorf("writing %s: %w", hdr.Name, err)
		}

		_, err = io.Copy(tw, tr) //nolint:gosec
		if err != nil {
			return fmt.Errorf("copying %s: %w", hdr.Name, err)
		}
	}

	err = tw.Close()
	if err != nil {
		return fmt.Errorf("finishing %s: %w", tarball, err)
	}

	err = gzOut.Close()
	if err != nil {
		return fmt.Errorf("finishing %s: %w", tarball, err)
	}

	return out.Close()
}
