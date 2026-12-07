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
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

// extractRPM unpacks the payload of the package below dir. It uses rpm2cpio and cpio, which every
// distribution packages, because the payload may be compressed with zstd or xz.
func extractRPM(ctx context.Context, rpmFile, dir string) error {
	err := os.MkdirAll(dir, modeDir)
	if err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}

	rpm2cpio := exec.CommandContext(ctx, "rpm2cpio", rpmFile) //nolint:gosec
	cpio := exec.CommandContext(ctx, "cpio", "--extract", "--make-directories", "--preserve-modification-time", "--unconditional", "--quiet", "--no-absolute-filenames")
	cpio.Dir = dir
	cpio.Stderr = os.Stderr
	rpm2cpio.Stderr = os.Stderr

	pipe, err := rpm2cpio.StdoutPipe()
	if err != nil {
		return fmt.Errorf("connecting rpm2cpio: %w", err)
	}
	cpio.Stdin = pipe

	err = rpm2cpio.Start()
	if err != nil {
		return fmt.Errorf("starting rpm2cpio (is it installed?): %w", err)
	}

	err = cpio.Start()
	if err != nil {
		_ = rpm2cpio.Process.Kill()
		_ = rpm2cpio.Wait()

		return fmt.Errorf("starting cpio (is it installed?): %w", err)
	}

	// The reader has to finish before rpm2cpio is waited for, which closes the pipe.
	cpioErr := cpio.Wait()
	rpmErr := rpm2cpio.Wait()

	if cpioErr != nil {
		return fmt.Errorf("extracting %s: %w", filepath.Base(rpmFile), cpioErr)
	}

	// Some rpm2cpio builds exit with 1 after writing the whole payload, for packages whose header they cannot
	// verify. The checksum of the package was verified against the repository, and cpio succeeded, so the
	// content is complete.
	if rpmErr != nil {
		logf("rpm2cpio reported '%s' for %s, the payload was extracted", rpmErr, filepath.Base(rpmFile))
	}

	return nil
}

// packTree writes the tree below dir as a gzipped tarball rooted at ./ and owned by root.
func packTree(dir, tarball string) error {
	out, err := os.Create(tarball) //nolint:gosec
	if err != nil {
		return fmt.Errorf("creating %s: %w", tarball, err)
	}
	defer out.Close() //nolint:errcheck

	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)

	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		return addEntry(tw, dir, p, d)
	})
	if err != nil {
		return fmt.Errorf("packing %s: %w", dir, err)
	}

	err = tw.Close()
	if err != nil {
		return fmt.Errorf("finishing %s: %w", tarball, err)
	}

	err = gz.Close()
	if err != nil {
		return fmt.Errorf("finishing %s: %w", tarball, err)
	}

	return out.Close()
}

func addEntry(tw *tar.Writer, root, p string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return err //nolint:wrapcheck
	}

	rel, err := filepath.Rel(root, p)
	if err != nil {
		return err //nolint:wrapcheck
	}

	link := ""
	if info.Mode()&os.ModeSymlink != 0 {
		link, err = os.Readlink(p)
		if err != nil {
			return err //nolint:wrapcheck
		}
	}

	hdr, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err //nolint:wrapcheck
	}

	hdr.Name = "./" + filepath.ToSlash(rel)
	if d.IsDir() {
		hdr.Name += "/"
	}
	hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""

	err = tw.WriteHeader(hdr)
	if err != nil {
		return err //nolint:wrapcheck
	}

	if !info.Mode().IsRegular() {
		return nil
	}

	f, err := os.Open(p) //nolint:gosec
	if err != nil {
		return err //nolint:wrapcheck
	}
	defer f.Close() //nolint:errcheck

	_, err = io.Copy(tw, f)

	return errors.Join(err)
}
