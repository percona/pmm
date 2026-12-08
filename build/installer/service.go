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
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPSPort = 443
	serviceName      = "pmm-server"
	unitPath         = "/etc/systemd/system/pmm-server.service"
	envDir           = "/etc/pmm-server"
	envPath          = envDir + "/pmm-server.env"
	readyURL         = "http://127.0.0.1:8080/v1/server/readyz"
	readyWait        = 15 * time.Minute
	maxRestarts      = 3
	pollInterval     = 5 * time.Second
	requestTimeout   = 3 * time.Second
)

const unitTemplate = `[Unit]
Description=Percona Monitoring and Management Server
Documentation=https://docs.percona.com/percona-monitoring-and-management/3/
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=pmm
Group=pmm
EnvironmentFile=/etc/pmm-server/pmm-server.env
Environment=PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
Environment=LD_LIBRARY_PATH=` + ldLibraryPath + `
Environment=LANG=en_US.utf8
# The host Python of pmm-init loads the bundled OpenSSL, which has no legacy provider module next to it.
Environment=CRYPTOGRAPHY_OPENSSL_NO_LEGACY=1
# pmm-init runs the initialization playbook of /opt/ansible with the inventory shipped there, so a host's own Ansible setup is left alone.
Environment=ANSIBLE_INVENTORY=` + ansibleDir + `/hosts
WorkingDirectory=/srv
RuntimeDirectory=pmm supervisor postgresql clickhouse-server
RuntimeDirectoryMode=0770
RuntimeDirectoryPreserve=yes
ExecStartPre=+/usr/bin/install -o pmm -g pmm -m 0660 /dev/null /run/nginx.pid
# The entrypoint and nginx open /dev/stdout and /dev/stderr, which fails on the socket systemd connects
# the journal with. A pipe works, and keeps the output in the journal.
ExecStart=/bin/bash -c 'exec ` + entrypointPath + ` > >(exec cat) 2>&1'
# supervisord stops its programs on SIGTERM, as it does under docker stop. The rest of the control group is
# killed only if it outlives them.
KillMode=mixed
TimeoutStopSec=180
Restart=on-failure
RestartSec=10
LimitNOFILE=1048576
AmbientCapabilities=CAP_NET_BIND_SERVICE
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
`

const envTemplate = `# PMM Server environment, read by systemd when the service starts.
# Documented variables: https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/env_var.html
# Apply a change with: systemctl restart pmm-server
PMM_DISTRIBUTION_METHOD=installer
# The server is updated by running a newer installer.
PMM_ENABLE_UPDATES=false
`

func (i *installer) installService() error {
	i.l.Info("Installing the systemd service")

	err := os.MkdirAll(envDir, modeDir)
	if err != nil {
		return fmt.Errorf("creating %s: %w", envDir, err)
	}

	if fileExists(envPath) {
		i.l.Infof("Keeping the existing %s", envPath)
		i.freshEnv = false
	} else {
		i.freshEnv = true

		content := envTemplate
		if password := os.Getenv("PMM_ADMIN_PASSWORD"); password != "" {
			if strings.ContainsAny(password, "\n\r") {
				return errors.New("PMM_ADMIN_PASSWORD must not contain line breaks")
			}
			content += "PMM_ADMIN_PASSWORD=" + password + "\n"
		}

		// Holds the admin password, so only root reads it.
		err = os.WriteFile(envPath, []byte(content), modeOwnerFile) //nolint:gosec
		if err != nil {
			return fmt.Errorf("writing %s: %w", envPath, err)
		}
	}

	unit := unitTemplate
	if i.hasExtensions() {
		unit = strings.Replace(unit, "WorkingDirectory=/srv\n", extensionsServerEnv+"WorkingDirectory=/srv\n", 1)

		err = configureExtensionsEnv(envPath)
		if err != nil {
			return err
		}

		err = i.installExtensionsService()
		if err != nil {
			return err
		}
	}

	err = os.WriteFile(unitPath, []byte(unit), modeFile)
	if err != nil {
		return fmt.Errorf("writing %s: %w", unitPath, err)
	}

	return i.run("systemctl", "daemon-reload")
}

// configureFirewall opens the HTTPS port, and the one PMM Clients on other hosts run tasks through when PMM Extensions
// is installed, in firewalld or ufw when it is active. It is best effort: a failure is reported, not fatal.
func (i *installer) configureFirewall() {
	ports := []string{fmt.Sprintf("%d/tcp", i.opts.httpsPort)}
	if i.hasExtensions() {
		ports = append(ports, fmt.Sprintf("%d/tcp", nomadPort))
	}

	_, err := exec.LookPath("firewall-cmd")
	if err == nil && exec.CommandContext(context.Background(), "firewall-cmd", "--state").Run() == nil {
		i.l.Infof("Opening %s in firewalld", strings.Join(ports, ", "))

		args := make([]string, 0, 1+len(ports))
		args = append(args, "--permanent")
		for _, p := range ports {
			args = append(args, "--add-port="+p)
		}

		err = i.run("firewall-cmd", args...)
		if err == nil {
			err = i.run("firewall-cmd", "--reload")
		}
		if err != nil {
			i.l.Warnf("Could not open %s in firewalld, open them manually: %s", strings.Join(ports, ", "), err)
		}

		return
	}

	_, err = exec.LookPath("ufw")
	if err == nil {
		out, err := exec.CommandContext(context.Background(), "ufw", "status").Output()
		if err == nil && strings.Contains(string(out), "Status: active") {
			for _, p := range ports {
				i.l.Infof("Opening %s in ufw", p)

				err = i.run("ufw", "allow", p)
				if err != nil {
					i.l.Warnf("Could not open %s in ufw, open it manually: %s", p, err)
				}
			}

			return
		}
	}

	i.l.Infof("No active firewall found, make sure %s are reachable by users and PMM Clients", strings.Join(ports, ", "))
}

func serviceState(name string) string {
	out, _ := exec.CommandContext(context.Background(), "systemctl", "is-active", name).Output() //nolint:gosec
	return strings.TrimSpace(string(out))
}

// serviceRestarts is how often systemd restarted the service after a failure since it was started.
func serviceRestarts() int {
	out, err := exec.CommandContext(context.Background(), "systemctl", "show", serviceName, "--property=NRestarts", "--value").Output()
	if err != nil {
		return 0
	}

	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0
	}

	return n
}

func (i *installer) waitReady() error {
	client := &http.Client{Timeout: requestTimeout}
	deadline := time.Now().Add(readyWait)

	for time.Now().Before(deadline) {
		resp, err := client.Get(readyURL) //nolint:noctx
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}

		if state := serviceState(serviceName); state == "failed" || state == "inactive" {
			return fmt.Errorf("the %s service is %s, see: journalctl -u %s and /srv/logs", serviceName, state, serviceName)
		}

		if restarts := serviceRestarts(); restarts >= maxRestarts {
			return fmt.Errorf("the %s service keeps failing and was restarted %d times, see: journalctl -u %s", serviceName, restarts, serviceName)
		}

		time.Sleep(pollInterval)
	}

	return fmt.Errorf("PMM Server did not become ready within %s, see: journalctl -u %s and /srv/logs", readyWait, serviceName)
}

// hostAddresses lists the IPv4 addresses users can reach this host on, the one of the default route first.
func hostAddresses() []string {
	var addrs []string

	// Connecting a UDP socket sends nothing, it only makes the kernel pick the route's source address.
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "udp4", "192.0.2.1:9")
	if err == nil {
		udp, ok := conn.LocalAddr().(*net.UDPAddr)
		if ok {
			addrs = append(addrs, udp.IP.String())
		}
		_ = conn.Close()
	}

	ifaceAddrs, err := net.InterfaceAddrs()
	if err != nil {
		return addrs
	}

	for _, a := range ifaceAddrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}

		ip := ipNet.IP.To4()
		if ip == nil || !ip.IsGlobalUnicast() || slices.Contains(addrs, ip.String()) {
			continue
		}
		addrs = append(addrs, ip.String())
	}

	return addrs
}

func (i *installer) printSummary(extensionsUp bool) {
	addresses := hostAddresses()
	if len(addresses) == 0 {
		addresses = []string{"<this-host>"}
	}

	i.l.Info("PMM Server is up and running")
	i.l.Info("Open one of these URLs in a browser (the certificate is self-signed):")

	for _, address := range addresses {
		url := "https://" + address
		if i.opts.httpsPort != defaultHTTPSPort {
			url += fmt.Sprintf(":%d", i.opts.httpsPort)
		}
		i.l.Infof("  %s", url)
	}

	switch {
	case !i.freshEnv:
		i.l.Info("Log in with your existing credentials")
	case os.Getenv("PMM_ADMIN_PASSWORD") != "":
		i.l.Info("Log in as 'admin' with the password you provided")
	default:
		i.l.Warn("Log in as 'admin' with the password 'admin' and change it right away")
	}

	if extensionsUp {
		i.l.Info("PMM Extensions is running: open the Apps menu in PMM")
	}

	i.l.Infof("Logs: journalctl -u %s and /srv/logs. Configuration: %s", serviceName, envPath)
}
