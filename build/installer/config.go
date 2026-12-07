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
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type fileSpec struct {
	// src is relative to the ansible directory shipped in the bundle.
	src  string
	dst  string
	mode os.FileMode
}

// roleFiles are the configuration files the Ansible roles copy into the Docker image.
// They are read from the bundled copy of build/ansible, so the image and the installer share one source.
var roleFiles = []fileSpec{
	{"roles/nginx/files/nginx.conf", "/etc/nginx/nginx.conf", 0o644},
	{"roles/nginx/files/conf.d/pmm.conf", "/etc/nginx/conf.d/pmm.conf", 0o644},
	{"roles/nginx/files/conf.d/pmm-ssl.conf", "/etc/nginx/conf.d/pmm-ssl.conf", 0o644},
	{"roles/nginx/files/ssl/ca-certs.pem", "/etc/nginx/ssl/ca-certs.pem", 0o644},
	{"roles/nginx/files/ssl/certificate.conf", "/etc/nginx/ssl/certificate.conf", 0o644},
	{"roles/nginx/files/ssl/dhparam.pem", "/etc/nginx/ssl/dhparam.pem", 0o644},
	{"roles/nginx/files/ssl/generate-ssl-certificate", "/var/lib/cloud/scripts/per-boot/generate-ssl-certificate", 0o755},
	{"roles/nginx/files/ssl/upgrade-certificate", "/var/lib/cloud/scripts/per-boot/upgrade-certificate", 0o755},
	{"roles/nginx/files/local-rss.xml", "/usr/share/pmm-server/static/local-rss.xml", 0o644},

	{"roles/clickhouse/files/dhparam.pem", "/etc/clickhouse-server/dhparam.pem", 0o664},
	{"roles/clickhouse/files/low-memory-config.xml", "/etc/clickhouse-server/low-memory-config.xml", 0o664},
	{"roles/clickhouse/files/default-config.xml", "/etc/clickhouse-server/default-config.xml", 0o664},
	{"roles/clickhouse/files/low-memory-users.xml", "/etc/clickhouse-server/low-memory-users.xml", 0o664},
	{"roles/clickhouse/files/default-users.xml", "/etc/clickhouse-server/default-users.xml", 0o664},
	{"roles/clickhouse/files/switch-config.sh", "/etc/clickhouse-server/switch-config.sh", 0o755},

	{"roles/grafana/files/grafana.ini", "/etc/grafana/grafana.ini", 0o644},
	{"roles/grafana/files/datasources.yml", "/usr/share/grafana/conf/provisioning/datasources/default.yml", 0o644},
	{"roles/grafana/files/plugins.yml", "/usr/share/grafana/conf/provisioning/plugins/default.yml", 0o644},
	{"roles/grafana/files/dashboards.yml", "/usr/share/grafana/conf/provisioning/dashboards/default.yml", 0o644},
	{"roles/grafana/files/change-admin-password", "/usr/local/sbin/change-admin-password", 0o755},

	{"roles/supervisord/files/supervisord.ini", "/etc/supervisord.d/supervisord.ini", 0o664},
	{"roles/supervisord/files/grafana.ini", "/etc/supervisord.d/grafana.ini", 0o664},
	{"roles/supervisord/files/pmm.ini", "/etc/supervisord.d/pmm.ini", 0o664},
}

// supervisordConf is what the Ansible role builds from the stock supervisord.conf by editing the same keys.
const supervisordConf = `[unix_http_server]
file = /run/supervisor/supervisor.sock
username = dummy
password = dummy

[supervisord]
logfile = /srv/logs/supervisord.log

[rpcinterface:supervisor]
supervisor.rpcinterface_factory = supervisor.rpcinterface:make_main_rpcinterface

[supervisorctl]
serverurl = unix:///run/supervisor/supervisor.sock
username = dummy
password = dummy

[include]
files = supervisord.d/*.ini
`

func (i *installer) installConfiguration() error {
	i.l.Info("Installing configuration")

	// The ansible tree is not packed into the component tarballs: the entrypoint runs scripts from it.
	if err := copyTree(filepath.Join(i.opts.payloadDir, "assets", "ansible"), ansibleDir); err != nil {
		return fmt.Errorf("installing %s: %w", ansibleDir, err)
	}

	if err := copyFile(filepath.Join(i.opts.payloadDir, "assets", "entrypoint.sh"), entrypointPath, 0o755); err != nil {
		return err
	}

	for _, f := range roleFiles {
		if err := copyFile(filepath.Join(ansibleDir, f.src), f.dst, f.mode); err != nil {
			return err
		}
	}

	if err := os.WriteFile("/etc/supervisord.conf", []byte(supervisordConf), 0o644); err != nil { //nolint:gosec
		return fmt.Errorf("writing supervisord.conf: %w", err)
	}

	if err := i.exposeNginx(); err != nil {
		return err
	}

	links := map[string]string{
		"/etc/clickhouse-server/switch-config.sh":   "/opt/switch-config.sh",
		"/etc/clickhouse-server/default-config.xml": "/etc/clickhouse-server/config.xml",
		"/etc/clickhouse-server/default-users.xml":  "/etc/clickhouse-server/users.xml",
		// pmm-managed renders the alerting rules there at runtime.
		"/srv/grafana/provisioning/alerting": "/usr/share/grafana/conf/provisioning/alerting",
	}

	for target, link := range links {
		if err := replaceSymlink(target, link); err != nil {
			return err
		}
	}

	// An existing file is kept: pmm-managed fills it in.
	if !fileExists("/etc/victoriametrics-promscrape.yml") {
		if err := os.WriteFile("/etc/victoriametrics-promscrape.yml", nil, 0o664); err != nil { //nolint:gosec
			return fmt.Errorf("creating the VictoriaMetrics scrape config: %w", err)
		}
	}

	return nil
}

// nginxListeners rewrites the listeners of the image, which are meant for a container that publishes ports
// selectively, into ones that do not expose the plain HTTP port and, unless asked for, the internal HTTPS port.
func nginxListeners(conf string, httpsPort int) (string, error) {
	const (
		plain    = "listen 8080;"
		internal = "listen 8443 ssl;"
	)

	if !strings.Contains(conf, plain) || !strings.Contains(conf, internal) {
		return "", fmt.Errorf("pmm.conf no longer contains '%s' and '%s', the installer has to be updated", plain, internal)
	}

	// pmm-agent on this host and the health check talk to these two, so they must stay reachable on loopback.
	conf = strings.Replace(conf, plain, "listen 127.0.0.1:8080;", 1)

	if httpsPort == internalPort {
		return conf, nil
	}

	return strings.Replace(conf, internal, fmt.Sprintf("listen 127.0.0.1:8443 ssl;\n    listen %d ssl;", httpsPort), 1), nil
}

func (i *installer) exposeNginx() error {
	const confPath = "/etc/nginx/conf.d/pmm.conf"

	data, err := os.ReadFile(confPath)
	if err != nil {
		return fmt.Errorf("reading %s: %w", confPath, err)
	}

	conf, err := nginxListeners(string(data), i.opts.httpsPort)
	if err != nil {
		return err
	}

	if err = os.WriteFile(confPath, []byte(conf), 0o644); err != nil { //nolint:gosec
		return fmt.Errorf("writing %s: %w", confPath, err)
	}

	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src) //nolint:gosec
	if err != nil {
		return fmt.Errorf("opening %s: %w", src, err)
	}
	defer in.Close() //nolint:errcheck

	if err = os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("creating the directory of %s: %w", dst, err)
	}

	if err = writeFile(in, dst, mode); err != nil {
		return fmt.Errorf("writing %s: %w", dst, err)
	}

	return nil
}

func copyTree(src, dst string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err //nolint:wrapcheck
	}

	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err //nolint:wrapcheck
		}

		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755) //nolint:wrapcheck
		}

		info, err := d.Info()
		if err != nil {
			return err //nolint:wrapcheck
		}

		return copyFile(path, target, info.Mode())
	})
}

func replaceSymlink(target, link string) error {
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return fmt.Errorf("creating the directory of %s: %w", link, err)
	}

	if err := os.RemoveAll(link); err != nil {
		return fmt.Errorf("replacing %s: %w", link, err)
	}

	if err := os.Symlink(target, link); err != nil {
		return fmt.Errorf("linking %s: %w", link, err)
	}

	return nil
}
