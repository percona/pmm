// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

// Package mongofix provides utilities for fixing MongoDB-related issues.
package mongofix

import (
	"context"
	"errors"
	"net/url"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// commandNotFoundCode is MongoDB's error code for a command the server does not know.
const commandNotFoundCode = 59

// ClientOptionsForDSN applies URI to Client.
func ClientOptionsForDSN(dsn string) (*options.ClientOptions, error) {
	clientOptions := options.Client().ApplyURI(dsn)
	e := clientOptions.Validate()
	if e != nil {
		return nil, e
	}

	// Workaround for PMM-9320
	// if username or password is set, need to replace it with correctly parsed credentials.
	parsedDsn, err := url.Parse(dsn)
	if err != nil {
		// for non-URI, do nothing (PMM-10265)
		return clientOptions, nil //nolint:nilerr
	}
	username := parsedDsn.User.Username()
	password, _ := parsedDsn.User.Password()
	if username != "" || password != "" {
		clientOptions.Auth.Username = username
		clientOptions.Auth.Password = password

		// set this flag to connect to arbiter when there authentication is enabled
		clientOptions.AuthenticateToAnything = new(true) //nolint:staticcheck
	}

	return clientOptions, nil
}

// ArbiterOnly reports whether the MongoDB server reachable through opts is a replica-set
// arbiter, read credential-free with hello since an arbiter rejects credentialed connections.
func ArbiterOnly(ctx context.Context, opts *options.ClientOptions) bool {
	anon := *opts
	anon.Auth = nil
	anon.AuthenticateToAnything = nil //nolint:staticcheck

	client, err := mongo.Connect(ctx, &anon)
	if err != nil {
		return false
	}
	defer client.Disconnect(ctx) //nolint:errcheck

	serverInfo := struct {
		ArbiterOnly bool `bson:"arbiterOnly"`
	}{}
	err = client.Database("admin").RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&serverInfo)
	cmdErr, ok := errors.AsType[mongo.CommandError](err)
	if ok && cmdErr.HasErrorCode(commandNotFoundCode) {
		err = client.Database("admin").RunCommand(ctx, bson.D{{Key: "isMaster", Value: 1}}).Decode(&serverInfo)
	}
	return err == nil && serverInfo.ArbiterOnly
}
