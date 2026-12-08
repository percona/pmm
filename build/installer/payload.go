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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
)

const manifestName = "manifest.json"

// Component types. Plain tarballs are laid out as a tree rooted at / and unpacked there.
const (
	componentTree   = "tree"
	componentClient = "client"
	// A rootfs is a filesystem that is unpacked below its own directory, not at /.
	componentRootfs = "rootfs"
)

type component struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// manifest describes the bundle the installer was packed with.
type manifest struct {
	Version    string      `json:"version"`
	Arch       string      `json:"arch"`
	Components []component `json:"components"`
}

func loadManifest(dir string) (manifest, error) {
	var m manifest

	data, err := os.ReadFile(filepath.Join(dir, manifestName)) //nolint:gosec
	if err != nil {
		return m, fmt.Errorf("reading bundle manifest: %w", err)
	}

	err = json.Unmarshal(data, &m)
	if err != nil {
		return m, fmt.Errorf("parsing bundle manifest: %w", err)
	}

	if m.Version == "" || m.Arch == "" || len(m.Components) == 0 {
		return m, errors.New("bundle manifest is incomplete")
	}

	return m, nil
}

func fileSHA256(file string) (string, error) {
	f, err := os.Open(file) //nolint:gosec
	if err != nil {
		return "", err //nolint:wrapcheck
	}
	defer f.Close() //nolint:errcheck

	h := sha256.New()
	_, err = io.Copy(h, f)
	if err != nil {
		return "", err //nolint:wrapcheck
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// verify checks every component against the checksum recorded when the bundle was built.
func (m manifest) verify(dir string) error {
	for _, c := range m.Components {
		sum, err := fileSHA256(filepath.Join(dir, c.File))
		if err != nil {
			return fmt.Errorf("checksumming component '%s': %w", c.Name, err)
		}

		if sum != c.SHA256 {
			return fmt.Errorf("component '%s' is corrupted: checksum %s does not match the expected %s", c.Name, sum, c.SHA256)
		}
	}

	return nil
}

// extractTarGz unpacks a gzipped tarball below root and returns the paths it created, relative to root.
// Existing directories keep their mode and owner, so unpacking a tree rooted at / does not touch /usr.
// Files are written beside their destination and renamed, so a running binary is replaced, not overwritten.
func extractTarGz(file, root string) ([]string, error) {
	f, err := os.Open(file) //nolint:gosec
	if err != nil {
		return nil, fmt.Errorf("opening tarball: %w", err)
	}
	defer f.Close() //nolint:errcheck

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("reading gzip stream: %w", err)
	}
	defer gz.Close() //nolint:errcheck

	var created []string

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return created, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading tarball: %w", err)
		}

		rel := path.Clean("/" + hdr.Name)
		if rel == "/" {
			continue
		}

		target := filepath.Join(root, filepath.FromSlash(rel))
		err = extractEntry(tr, hdr, target, root)
		if err != nil {
			return nil, fmt.Errorf("extracting '%s': %w", rel, err)
		}

		if hdr.Typeflag != tar.TypeDir {
			created = append(created, rel)
		}
	}
}

func extractEntry(tr *tar.Reader, hdr *tar.Header, target, root string) error {
	err := os.MkdirAll(filepath.Dir(target), modeDir)
	if err != nil {
		return err //nolint:wrapcheck
	}

	switch hdr.Typeflag {
	case tar.TypeDir:
		st, err := os.Lstat(target)
		if err == nil && st.IsDir() {
			return nil
		}
		// A symlink an earlier install made in place of a directory is made again by the configuration step.
		if err == nil && st.Mode()&os.ModeSymlink != 0 {
			err = os.Remove(target)
			if err != nil {
				return err //nolint:wrapcheck
			}
		}
		return os.MkdirAll(target, hdr.FileInfo().Mode().Perm()|modeOwnerDir) //nolint:wrapcheck

	case tar.TypeReg:
		return writeFile(tr, target, hdr.FileInfo().Mode()) //nolint:wrapcheck

	case tar.TypeSymlink:
		err := os.RemoveAll(target)
		if err != nil {
			return err //nolint:wrapcheck
		}
		return os.Symlink(hdr.Linkname, target) //nolint:wrapcheck

	case tar.TypeLink:
		source := filepath.Join(root, filepath.FromSlash(path.Clean("/"+hdr.Linkname)))
		err := os.RemoveAll(target)
		if err != nil {
			return err //nolint:wrapcheck
		}
		return os.Link(source, target) //nolint:wrapcheck

	default:
		return fmt.Errorf("unsupported entry type %d", hdr.Typeflag)
	}
}

func writeFile(r io.Reader, target string, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".pmm-installer-*")
	if err != nil {
		return err //nolint:wrapcheck
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck

	_, err = io.Copy(tmp, r)
	if err != nil {
		_ = tmp.Close()
		return err //nolint:wrapcheck
	}

	err = tmp.Close()
	if err != nil {
		return err //nolint:wrapcheck
	}

	err = os.Chmod(tmp.Name(), mode.Perm()|(mode&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky)))
	if err != nil {
		return err //nolint:wrapcheck
	}

	return os.Rename(tmp.Name(), target) //nolint:wrapcheck
}
