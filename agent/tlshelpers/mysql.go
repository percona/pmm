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

	"github.com/go-sql-driver/mysql"

	agentv1 "github.com/percona/pmm/api/agent/v1"
)

// RegisterMySQLCerts is used for register TLS config before sql.Open is called.
func RegisterMySQLCerts(files map[string]string, tlsSkipVerify bool) error {
	if files == nil {
		return nil
	}

	tlsConfig := &tls.Config{
		InsecureSkipVerify: tlsSkipVerify, // #nosec G402
	}

	var certs []tls.Certificate
	// Only load client cert/key if both are provided
	if files[agentv1.TLSCertFileName] != "" && files[agentv1.TLSKeyFileName] != "" {
		cert, err := tls.X509KeyPair([]byte(files[agentv1.TLSCertFileName]), []byte(files[agentv1.TLSKeyFileName]))
		if err != nil {
			return fmt.Errorf("register MySQL client cert failed: %w", err)
		}

		certs = append(certs, cert)
	}

	if len(certs) != 0 {
		tlsConfig.Certificates = certs
	}

	ca := x509.NewCertPool()
	if ok := ca.AppendCertsFromPEM([]byte(files[agentv1.TLSCaFileName])); ok {
		tlsConfig.RootCAs = ca
	}

	err := mysql.RegisterTLSConfig("custom", tlsConfig)
	if err != nil {
		return fmt.Errorf("register MySQL CA cert failed: %w", err)
	}

	return nil
}

// RegisterProxySQLCerts registers the files like RegisterMySQLCerts, but refuses a CA without certificates, as proxysql_exporter does.
func RegisterProxySQLCerts(files map[string]string, tlsSkipVerify bool) error {
	ca := files[agentv1.TLSCaFileName]
	if ca != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(ca)) {
		return errors.New("register ProxySQL CA cert failed: no PEM certificates found")
	}

	return RegisterMySQLCerts(files, tlsSkipVerify)
}

// DeregisterMySQLCerts is used for deregister TLS config.
func DeregisterMySQLCerts() {
	mysql.DeregisterTLSConfig("custom")
}
