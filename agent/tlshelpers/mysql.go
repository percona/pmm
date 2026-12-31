// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package tlshelpers contains helpers for databases tls connections.
package tlshelpers

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"

	agentv1 "github.com/percona/pmm/api/agent/v1"
)

// RegisterMySQLCerts is used for register TLS config before sql.Open is called.
func RegisterMySQLCerts(files map[string]string, tlsSkipVerify bool) error {
	if files == nil {
		return nil
	}

	tlsConfig, err := mysqlTLSConfig(files, tlsSkipVerify)
	if err != nil {
		return fmt.Errorf("register MySQL client cert failed: %w", err)
	}

	err = mysql.RegisterTLSConfig("custom", tlsConfig)
	if err != nil {
		return fmt.Errorf("register MySQL CA cert failed: %w", err)
	}

	return nil
}

// ParseProxySQLDSN parses a ProxySQL DSN. With TLS files, the connection gets a TLS config of its own built from them
// instead of the one registered under the name in the DSN, which other connections can replace.
func ParseProxySQLDSN(dsn string, files map[string]string, tlsSkipVerify bool) (*mysql.Config, error) {
	if len(files) == 0 {
		return mysql.ParseDSN(dsn)
	}

	ca := files[agentv1.TLSCaFileName]
	if ca != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(ca)) {
		return nil, errors.New("invalid ProxySQL CA: no PEM certificates found")
	}

	tlsConfig, err := mysqlTLSConfig(files, tlsSkipVerify)
	if err != nil {
		return nil, fmt.Errorf("invalid ProxySQL client certificate: %w", err)
	}

	cfg, err := mysql.ParseDSN(withoutTLSParam(dsn))
	if err != nil {
		return nil, err
	}

	cfg.TLS = tlsConfig
	return cfg, nil
}

// withoutTLSParam removes the tls parameter from a DSN, finding the parameters as mysql.ParseDSN does: after the first
// "?" that follows the last "/".
func withoutTLSParam(dsn string) string {
	slash := strings.LastIndex(dsn, "/")
	question := strings.Index(dsn[slash+1:], "?")
	if question < 0 {
		return dsn
	}

	start := slash + 1 + question + 1
	params := slices.DeleteFunc(strings.Split(dsn[start:], "&"), func(param string) bool {
		name, _, _ := strings.Cut(param, "=")
		return name == "tls"
	})

	return dsn[:start] + strings.Join(params, "&")
}

// mysqlTLSConfig builds the TLS config of a MySQL connection from its TLS files.
func mysqlTLSConfig(files map[string]string, tlsSkipVerify bool) (*tls.Config, error) {
	tlsConfig := &tls.Config{
		InsecureSkipVerify: tlsSkipVerify, // #nosec G402
	}

	// Only load client cert/key if both are provided
	if files[agentv1.TLSCertFileName] != "" && files[agentv1.TLSKeyFileName] != "" {
		cert, err := tls.X509KeyPair([]byte(files[agentv1.TLSCertFileName]), []byte(files[agentv1.TLSKeyFileName]))
		if err != nil {
			return nil, err
		}

		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	ca := x509.NewCertPool()
	if ok := ca.AppendCertsFromPEM([]byte(files[agentv1.TLSCaFileName])); ok {
		tlsConfig.RootCAs = ca
	}

	return tlsConfig, nil
}

// DeregisterMySQLCerts is used for deregister TLS config.
func DeregisterMySQLCerts() {
	mysql.DeregisterTLSConfig("custom")
}
