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

// Package dump wraps pmm-dump integration.
package dump

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// ErrDumpAlreadyRunning is an exported error indicating that pmm-dump is already running.
var ErrDumpAlreadyRunning = status.Error(codes.FailedPrecondition, "pmm-dump already running.")

const (
	pmmDumpBin = "pmm-dump"
	dumpsDir   = "/srv/dump"
)

// URLs contains the URLs for Clickhouse and VictoriaMetrics.
type URLs struct {
	ClickhouseURL string
	VMURL         string
}

// Service represents the dump service.
type Service struct {
	l *logrus.Entry

	db   *reform.DB
	urls *URLs

	running atomic.Bool

	rw     sync.RWMutex
	cancel context.CancelFunc
}

// New creates a new instance of the dump service..
func New(db *reform.DB, urls *URLs) *Service {
	return &Service{
		l:    logrus.WithField("component", "services/dump"),
		db:   db,
		urls: urls,
	}
}

// Params represents the parameters for configuring the dump service.
type Params struct {
	Token              string
	Cookie             string
	User               string
	Password           string
	ServiceNames       []string
	StartTime          *time.Time
	EndTime            *time.Time
	ExportQAN          bool
	IgnoreLoad         bool
	EnableEncryption   bool
	EncryptionPassword string
}

// StartDump initiates the process of creating and managing dumps in the dump service.
func (s *Service) StartDump(params *Params) (string, error) {
	// Check if some pmm-dump already running.
	if !s.running.CompareAndSwap(false, true) {
		return "", ErrDumpAlreadyRunning
	}

	dump, err := models.CreateDump(s.db.Querier, models.CreateDumpParams{
		ServiceNames: params.ServiceNames,
		StartTime:    params.StartTime,
		EndTime:      params.EndTime,
		ExportQAN:    params.ExportQAN,
		IgnoreLoad:   params.IgnoreLoad,
		Encrypted:    params.EnableEncryption,
	})
	if err != nil {
		s.running.Store(false)
		return "", fmt.Errorf("failed to create dump: %w", err)
	}

	l := s.l.WithField("dump_id", dump.ID)

	ctx, cancel := context.WithCancel(context.Background())

	s.rw.Lock()
	s.cancel = cancel
	s.rw.Unlock()

	// include both service names and node names in the instances flag
	// that way, pmm-dump is able to export both OS metrics and QAN metrics.
	instances := make([]string, 0, len(params.ServiceNames))
	nodeNames := make(map[string]struct{})
	for _, serviceName := range params.ServiceNames {
		service, err := models.FindServiceByName(s.db.Querier, serviceName)
		if err != nil {
			s.running.Store(false)
			return "", fmt.Errorf("failed to find service %s: %w", serviceName, err)
		}
		node, err := models.FindNodeByID(s.db.Querier, service.NodeID)
		if err != nil {
			s.running.Store(false)
			return "", fmt.Errorf("failed to find node for service %s: %w", serviceName, err)
		}
		instances = append(instances, serviceName)
		nodeNames[node.NodeName] = struct{}{}
	}
	for nodeName := range nodeNames {
		instances = append(instances, nodeName)
	}

	pmmDumpCmd := pmmDumpCommand(ctx, s.urls, dump.ID, instances, params)

	pReader, pWriter := io.Pipe()
	pmmDumpCmd.Stdout = pWriter
	pmmDumpCmd.Stderr = pWriter

	go func() {
		defer pReader.Close() //nolint:errcheck

		err := s.persistLogs(dump.ID, pReader, params.EncryptionPassword)
		if err != nil && !errors.Is(err, context.Canceled) {
			l.Errorf("Dump logs persisting failed: %v", err)
		}

		l.Info("Dump logs saved.")
	}()

	go func() {
		// Switch running flag back to false
		defer s.running.Store(false)
		defer s.cancel()
		defer pWriter.Close() //nolint:errcheck

		err := pmmDumpCmd.Run()
		if err != nil {
			l.Errorf("Failed to execute pmm-dump: %v", err)

			s.setDumpStatus(dump.ID, models.DumpStatusError)
			return
		}

		s.setDumpStatus(dump.ID, models.DumpStatusSuccess)
		l.WithField("dump_id", dump.ID).Info("Dump done.")
	}()

	return dump.ID, nil
}

// pmmDumpCommand returns the pmm-dump command that exports the given instances.
func pmmDumpCommand(ctx context.Context, urls *URLs, dumpID string, instances []string, params *Params) *exec.Cmd {
	cmd := exec.CommandContext(ctx, //nolint:gosec
		pmmDumpBin,
		"export",
		"--pmm-url=http://127.0.0.1:8080",
		"--dump-path="+getDumpFilePath(dumpID, false))
	// The ClickHouse and VictoriaMetrics URLs can carry passwords, so they go into this process's environment, not its command line.
	cmd.Env = append(pmmDumpEnv(os.Environ()),
		"PMM_DUMP_CLICK_HOUSE_URL="+urls.ClickhouseURL,
		"PMM_DUMP_VICTORIA_METRICS_URL="+urls.VMURL)
	cmd.Env = append(cmd.Env, pmmDumpCredentials(params)...)

	for _, instance := range instances {
		cmd.Args = append(cmd.Args, "--instance="+instance)
	}

	if params.StartTime != nil {
		cmd.Args = append(cmd.Args, "--start-ts="+params.StartTime.Format(time.RFC3339))
	}

	if params.EndTime != nil {
		cmd.Args = append(cmd.Args, "--end-ts="+params.EndTime.Format(time.RFC3339))
	}

	if params.ExportQAN {
		cmd.Args = append(cmd.Args, "--dump-qan")
	}

	if params.IgnoreLoad {
		cmd.Args = append(cmd.Args, "--ignore-load")
	}

	if params.EnableEncryption {
		// Without --no-just-key, pmm-dump logs only errors and the password of an encrypted export.
		cmd.Args = append(cmd.Args, "--encryption", "--no-just-key")
	} else {
		cmd.Args = append(cmd.Args, "--no-encryption")
	}

	return cmd
}

// DeleteDump removes a specific dump associated with the dump service.
func (s *Service) DeleteDump(dumpID string) error {
	dump, err := models.FindDumpByID(s.db.Querier, dumpID)
	if err != nil {
		return fmt.Errorf("failed to find dump: %w", err)
	}

	filePath := getDumpFilePath(dump.ID, dump.Encrypted)
	err = validateFilePath(filePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	err = os.Remove(filePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to remove pmm-dump files: %w", err)
	}

	err = models.DeleteDump(s.db.Querier, dumpID)
	if err != nil {
		return fmt.Errorf("failed to delete dump: %w", err)
	}

	return nil
}

// GetFilePathsForDumps retrieves the file paths associated with the dumps managed by the dump service.
func (s *Service) GetFilePathsForDumps(dumpIDs []string) (map[string]string, error) {
	dumps, err := models.FindDumpsByIDs(s.db.Querier, dumpIDs)
	if err != nil {
		return nil, err
	}

	res := make(map[string]string, len(dumps))
	for _, d := range dumps {
		if d.Status != models.DumpStatusSuccess {
			s.l.Warnf("Dump with id %s is in %s state. Skipping it.", d.ID, d.Status)
			continue
		}
		filePath := getDumpFilePath(d.ID, d.Encrypted)
		err = validateFilePath(filePath)
		if err != nil {
			return nil, err
		}

		res[d.ID] = filePath
	}

	return res, nil
}

func (s *Service) setDumpStatus(dumpID string, status models.DumpStatus) {
	err := s.db.InTransaction(func(t *reform.TX) error {
		return models.UpdateDumpStatus(t.Querier, dumpID, status)
	})
	if err != nil {
		s.l.Warnf("Failed to update dump status: %+v", err)
	}
}

// pmmDumpCredentials passes credentials as environment variables, because pmm-dump records its arguments in the archive.
func pmmDumpCredentials(params *Params) []string {
	var env []string
	if params.Token != "" {
		env = append(env, "PMM_TOKEN="+params.Token)
	}
	if params.Cookie != "" {
		env = append(env, "PMM_COOKIE="+params.Cookie)
	}
	if params.User != "" {
		env = append(env, "PMM_USER="+params.User, "PMM_PASS="+params.Password)
	}
	if params.EnableEncryption {
		env = append(env, "PMM_DUMP_PASS="+params.EncryptionPassword)
	}
	return env
}

// persistLogs saves pmm-dump output without the encryption password, which pmm-dump prints when it finishes.
func (s *Service) persistLogs(dumpID string, r io.Reader, encryptionPassword string) error {
	scanner := bufio.NewScanner(r)
	var err error
	var chunkN atomic.Uint32

	for scanner.Scan() {
		line := scanner.Text()
		if encryptionPassword != "" {
			line = strings.ReplaceAll(line, encryptionPassword, "***")
		}
		nErr := s.saveLogChunk(dumpID, chunkN.Add(1)-1, line, false)
		if nErr != nil {
			s.l.Warnf("Failed to read pmm-dump logs: %v", nErr)
			return nErr
		}
	}

	err = scanner.Err()
	if err != nil {
		s.l.Warnf("Failed to read pmm-dump logs: %+v", err)
		nErr := s.saveLogChunk(dumpID, chunkN.Add(1)-1, err.Error(), false)
		if nErr != nil {
			return nErr
		}
	}

	nErr := s.saveLogChunk(dumpID, chunkN.Add(1)-1, "", true)
	if nErr != nil {
		return nErr
	}

	return nil
}

func (s *Service) saveLogChunk(dumpID string, chunkN uint32, text string, last bool) error {
	_, err := models.CreateDumpLog(s.db.Querier, models.CreateDumpLogParams{
		DumpID:    dumpID,
		ChunkID:   atomic.AddUint32(&chunkN, 1) - 1,
		Data:      text,
		LastChunk: last,
	})
	if err != nil {
		return fmt.Errorf("failed to save pmm-dump log chunk: %w", err)
	}

	return nil
}

func getDumpFilePath(id string, encrypted bool) string {
	s := fmt.Sprintf("%s/%s.tar.gz", dumpsDir, id)
	if encrypted {
		s += ".enc"
	}
	return s
}

func validateFilePath(path string) error {
	c := filepath.Clean(path)
	r, err := filepath.EvalSymlinks(c)
	if err != nil {
		return fmt.Errorf("unsafe or invalid dump filepath: %w", err)
	}

	if path != r {
		return fmt.Errorf("actual file path doesn't match expected, that may be caused by symlinks "+
			"or path traversal, expected path: %s, actual: %s", path, r)
	}

	return nil
}

// pmmDumpEnv returns environ without the variables that pmm-dump reads: inherited, they would set its flags.
func pmmDumpEnv(environ []string) []string {
	res := make([]string, 0, len(environ))
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "PMM_URL", "PMM_HOST", "PMM_PORT", "PMM_USER", "PMM_PASS", "PMM_TOKEN", "PMM_COOKIE":
			continue
		}
		if strings.HasPrefix(name, "PMM_DUMP_") {
			continue
		}
		res = append(res, kv)
	}
	return res
}
