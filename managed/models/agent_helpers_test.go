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

package models_test

import (
	"testing"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
	"github.com/percona/pmm/managed/utils/secrets"
	"github.com/percona/pmm/managed/utils/testdb"
	"github.com/percona/pmm/managed/utils/tests"
	"github.com/percona/pmm/version"
)

// changeAgent is the fetch-then-apply pair that models.ChangeAgent used to wrap. That wrapper was
// dropped once it had no production caller left; the tests still need both steps.
func changeAgent(q *reform.Querier, agentID string, params *models.ChangeAgentParams) (*models.Agent, error) {
	row, err := models.FindAgentByID(q, agentID)
	if err != nil {
		return nil, err
	}

	return models.ApplyAgentChange(q, row, params)
}

func TestAgentHelpers(t *testing.T) {
	now, origNowF := models.Now(), models.Now
	models.Now = func() time.Time {
		return now
	}
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	defer func() {
		models.Now = origNowF
		require.NoError(t, sqlDB.Close())
	}()

	setup := func(t *testing.T) (*reform.Querier, func(t *testing.T)) {
		t.Helper()
		db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
		tx, err := db.Begin()
		require.NoError(t, err)
		q := tx.Querier

		for _, str := range []reform.Struct{
			&models.Node{
				NodeID:   "N1",
				NodeType: models.GenericNodeType,
				NodeName: "Node with Service",
			},
			&models.Node{
				NodeID:   "N2",
				NodeType: models.GenericNodeType,
				NodeName: "N2 with PushMetrics",
			},
			&models.Node{
				NodeID:     "N3",
				NodeType:   models.RemoteRDSNodeType,
				NodeName:   "RDS node with an instance identifier",
				Address:    "rds1.abcdef.eu-north-1.rds.amazonaws.com",
				InstanceID: "rds1",
			},
			&models.Node{
				NodeID:   "N4",
				NodeType: models.RemoteRDSNodeType,
				NodeName: "RDS node missing its instance identifier",
				Address:  "rds2.abcdef.eu-north-1.rds.amazonaws.com",
			},

			&models.Service{
				ServiceID:   "S1",
				ServiceType: models.MySQLServiceType,
				ServiceName: "Service on N1",
				NodeID:      "N1",
				Address:     pointer.ToStringOrNil("127.0.0.1"),
				Port:        pointer.ToUint16OrNil(3306),
			},

			&models.Agent{
				AgentID:      "A1",
				AgentType:    models.PMMAgentType,
				RunsOnNodeID: new("N1"),
			},
			&models.Agent{
				AgentID:      "A2",
				AgentType:    models.MySQLdExporterType,
				PMMAgentID:   new("A1"),
				RunsOnNodeID: nil,
				ServiceID:    new("S1"),
			},
			&models.Agent{
				AgentID:      "A3",
				AgentType:    models.NodeExporterType,
				PMMAgentID:   new("A1"),
				RunsOnNodeID: nil,
				NodeID:       new("N1"),
			},
			&models.Agent{
				AgentID:      "A4",
				AgentType:    models.PMMAgentType,
				RunsOnNodeID: new("N2"),
			},
			&models.Agent{
				AgentID:      "A5",
				AgentType:    models.NodeExporterType,
				PMMAgentID:   new("A4"),
				RunsOnNodeID: nil,
				NodeID:       new("N2"),
				ListenPort:   new(uint16(8200)),
				ExporterOptions: models.ExporterOptions{
					PushMetrics: true,
				},
			},
			&models.Agent{
				AgentID:      "A6",
				AgentType:    models.MySQLdExporterType,
				PMMAgentID:   new("A4"),
				RunsOnNodeID: nil,
				NodeID:       new("N2"),
				ListenPort:   new(uint16(8200)),
			},
			&models.Agent{
				AgentID:       "A7",
				AgentType:     models.PostgresExporterType,
				PMMAgentID:    new("A4"),
				RunsOnNodeID:  nil,
				NodeID:        new("N1"),
				ListenPort:    new(uint16(8200)),
				TLS:           true,
				TLSSkipVerify: true,
				ExporterOptions: models.ExporterOptions{
					MetricsResolutions: &models.MetricsResolutions{
						HR: 1 * time.Minute,
						MR: 5 * time.Minute,
						LR: 15 * time.Minute,
					},
				},
				PostgreSQLOptions: models.PostgreSQLOptions{
					SSLCa:   "ssl_ca",
					SSLCert: "ssl_cert",
					SSLKey:  "ssl_key",
				},
			},
			&models.Agent{
				AgentID:      "A12",
				AgentType:    models.PMMAgentType,
				RunsOnNodeID: new("N1"),
			},
			&models.Agent{
				AgentID:       "A8",
				AgentType:     models.MongoDBExporterType,
				PMMAgentID:    new("A12"),
				RunsOnNodeID:  nil,
				NodeID:        new("N1"),
				ListenPort:    new(uint16(8200)),
				TLS:           true,
				TLSSkipVerify: true,
				MongoDBOptions: models.MongoDBOptions{
					TLSCertificateKey:             "tls_certificate_key",
					TLSCertificateKeyFilePassword: "tls_certificate_key_file_password",
					TLSCa:                         "tls_ca",
					AuthenticationMechanism:       "authentication_mechanism",
					AuthenticationDatabase:        "authentication_database",
					StatsCollections:              nil,
					CollectionsLimit:              0, // no limit
				},
			},
			&models.Agent{
				AgentID:       "A9",
				AgentType:     models.MongoDBExporterType,
				PMMAgentID:    new("A12"),
				RunsOnNodeID:  nil,
				NodeID:        new("N1"),
				ListenPort:    new(uint16(8200)),
				TLS:           true,
				TLSSkipVerify: true,
				MongoDBOptions: models.MongoDBOptions{
					TLSCertificateKey:             "tls_certificate_key",
					TLSCertificateKeyFilePassword: "tls_certificate_key_file_password",
					TLSCa:                         "tls_ca",
					AuthenticationMechanism:       "authentication_mechanism",
					AuthenticationDatabase:        "authentication_database",
					StatsCollections:              []string{"col1", "col2", "col3"},
					CollectionsLimit:              79014,
					EnableAllCollectors:           true,
				},
			},
			&models.Agent{
				AgentID:       "A10",
				AgentType:     models.MongoDBExporterType,
				PMMAgentID:    new("A12"),
				RunsOnNodeID:  nil,
				NodeID:        new("N1"),
				ListenPort:    new(uint16(8200)),
				TLS:           true,
				TLSSkipVerify: true,
			},
			&models.Agent{
				AgentID:      "A11",
				AgentType:    models.NomadAgentType,
				PMMAgentID:   new("A12"),
				RunsOnNodeID: nil,
				NodeID:       new("N1"),
				ListenPort:   new(uint16(8201)),
				ExporterOptions: models.ExporterOptions{
					PushMetrics: true,
				},
			},
		} {
			require.NoError(t, q.Insert(str))
		}

		teardown := func(t *testing.T) {
			t.Helper()
			require.NoError(t, tx.Rollback())
		}
		return q, teardown
	}

	t.Run("CreateAgentRDSExporterRequiresNodeInstanceID", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		// N3 carries a DB instance identifier, so the exporter has something to scrape.
		agent, err := models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "A1",
			NodeID:     "N3",
		})
		require.NoError(t, err)
		assert.Equal(t, models.RDSExporterType, agent.AgentType)

		// N4 does not. rds_exporter would start, report RUNNING and scrape nothing,
		// so creation must be refused rather than producing a dead agent.
		_, err = models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "A1",
			NodeID:     "N4",
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, `node N4 has no DB instance identifier`, err)
	})

	t.Run("CreateAgentRDSExporterRoleARNRequiresPMMAgent340", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		require.NoError(t, q.Insert(&models.Node{
			NodeID: "RN", NodeType: models.RemoteRDSNodeType, NodeName: "rds node for version gate",
			Address: "rds.example.com", InstanceID: "rds-inst",
		}))
		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-old", AgentType: models.PMMAgentType, RunsOnNodeID: new("RN"), Version: new("3.3.1"),
		}))
		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-new", AgentType: models.PMMAgentType, RunsOnNodeID: new("RN"), Version: new("3.4.0"),
		}))

		roleARN := "arn:aws:iam::123456789012:role/pmm-monitoring"

		// A pre-3.4.0 pmm-agent bundles an rds_exporter that cannot assume a role from ambient
		// credentials, so creating a role-based exporter on it must be refused.
		_, err := models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-old", NodeID: "RN",
			AWSOptions: models.AWSOptions{AWSRoleARN: roleARN},
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "AWS IAM role assumption", err)

		// A 3.4.0 pmm-agent supports it.
		agent, err := models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-new", NodeID: "RN",
			AWSOptions: models.AWSOptions{AWSRoleARN: roleARN},
		})
		require.NoError(t, err)
		assert.Equal(t, roleARN, agent.AWSOptions.AWSRoleARN)

		// A pmm-agent that has not reported a version yet (never connected) may be too old, so it
		// is refused too rather than stored and then withheld by the state updater.
		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-noversion", AgentType: models.PMMAgentType, RunsOnNodeID: new("RN"),
		}))
		_, err = models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-noversion", NodeID: "RN",
			AWSOptions: models.AWSOptions{AWSRoleARN: roleARN},
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "has no version info", err)

		// A pmm-agent whose version is present but unparseable is refused.
		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-bad", AgentType: models.PMMAgentType, RunsOnNodeID: new("RN"), Version: new("not-a-version"),
		}))
		_, err = models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-bad", NodeID: "RN",
			AWSOptions: models.AWSOptions{AWSRoleARN: roleARN},
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "failed to parse", err)

		// Static keys are unaffected by the gate; they work on the old agent.
		_, err = models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-old", NodeID: "RN",
			AWSOptions: models.AWSOptions{AWSAccessKey: "AKIA", AWSSecretKey: "secret"},
		})
		require.NoError(t, err)
	})

	t.Run("VaultPath", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-old", AgentType: models.PMMAgentType, RunsOnNodeID: new("N1"), Version: new("3.9.1"),
		}))
		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-new", AgentType: models.PMMAgentType, RunsOnNodeID: new("N1"), Version: new("3.11.0"),
		}))

		// An older pmm-agent would use the tokens as the credentials.
		_, err := models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-old", ServiceID: "S1", VaultPath: "secret/data/pmm/mysql",
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "Credentials stored in Vault", err)

		_, err = models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-new", ServiceID: "S1", Password: "p", VaultPath: "secret/data/pmm/mysql",
		})
		tests.AssertGRPCErrorRE(t, codes.InvalidArgument, "Password and Vault path are mutually exclusive", err)

		_, err = models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-new", ServiceID: "S1", VaultPath: "secret/../mysql",
		})
		tests.AssertGRPCErrorRE(t, codes.InvalidArgument, "relative segment", err)

		agent, err := models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-new", ServiceID: "S1", Username: "pmm", VaultPath: "/secret/data/pmm/mysql/",
		})
		require.NoError(t, err)
		assert.Equal(t, "secret/data/pmm/mysql", pointer.GetString(agent.VaultPath))
		assert.Nil(t, agent.Password)

		// A password replaces the Vault path, and a Vault path the password.
		changed, err := changeAgent(q, agent.AgentID, &models.ChangeAgentParams{Password: new("p")})
		require.NoError(t, err)
		assert.Nil(t, changed.VaultPath)
		assert.Equal(t, "p", changed.Password.Reveal())

		changed, err = changeAgent(q, agent.AgentID, &models.ChangeAgentParams{VaultPath: new("secret/data/pmm/other")})
		require.NoError(t, err)
		assert.Equal(t, "secret/data/pmm/other", pointer.GetString(changed.VaultPath))
		assert.Nil(t, changed.Password)

		_, err = changeAgent(q, agent.AgentID, &models.ChangeAgentParams{Password: new("p"), VaultPath: new("secret/data/pmm/mysql")})
		tests.AssertGRPCErrorRE(t, codes.InvalidArgument, "Password and Vault path are mutually exclusive", err)

		changed, err = changeAgent(q, agent.AgentID, &models.ChangeAgentParams{VaultPath: new("")})
		require.NoError(t, err)
		assert.Nil(t, changed.VaultPath)

		// The version gate applies only when a request sets a Vault path.
		old, err := models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-old", ServiceID: "S1", Username: "pmm", Password: "p",
		})
		require.NoError(t, err)
		_, err = changeAgent(q, old.AgentID, &models.ChangeAgentParams{VaultPath: new("secret/data/pmm/mysql")})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "Credentials stored in Vault", err)
		_, err = changeAgent(q, old.AgentID, &models.ChangeAgentParams{Enabled: new(false)})
		require.NoError(t, err)
	})

	t.Run("TLSFromVault", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-old", AgentType: models.PMMAgentType, RunsOnNodeID: new("N1"), Version: new("3.9.1"),
		}))
		require.NoError(t, q.Insert(&models.Agent{
			AgentID: "PA-new", AgentType: models.PMMAgentType, RunsOnNodeID: new("N1"), Version: new("3.11.0"),
		}))
		const ref = "vault:secret/data/pmm/mysql#tls_key"

		// A reference alone, without a Vault path, needs a pmm-agent that reads it.
		_, err := models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-old", ServiceID: "S1", Username: "pmm", Password: "p", MySQLOptions: models.MySQLOptions{TLSKey: ref},
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "Credentials stored in Vault", err)

		_, err = models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-new", ServiceID: "S1", Username: "pmm", Password: "p", MySQLOptions: models.MySQLOptions{TLSKey: "vault:secret/data/pmm"},
		})
		tests.AssertGRPCErrorRE(t, codes.InvalidArgument, "Invalid tls_key", err)

		agent, err := models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-new", ServiceID: "S1", Username: "pmm", Password: "p", MySQLOptions: models.MySQLOptions{TLSKey: ref},
		})
		require.NoError(t, err)
		agent, err = models.FindAgentByID(q, agent.AgentID)
		require.NoError(t, err)
		assert.Equal(t, ref, agent.MySQLOptions.TLSKey)
		assert.True(t, agent.UsesVault())

		// A change that sets a reference is gated too, while other changes are not.
		old, err := models.CreateAgent(q, models.MySQLdExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA-old", ServiceID: "S1", Username: "pmm", Password: "p",
		})
		require.NoError(t, err)
		_, err = changeAgent(q, old.AgentID, &models.ChangeAgentParams{MySQLOptions: &models.ChangeMySQLOptions{TLSKey: new(ref)}})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "Credentials stored in Vault", err)
		_, err = changeAgent(q, old.AgentID, &models.ChangeAgentParams{MySQLOptions: &models.ChangeMySQLOptions{TLSKey: new("KEY")}})
		require.NoError(t, err)
		_, err = changeAgent(q, agent.AgentID, &models.ChangeAgentParams{MySQLOptions: &models.ChangeMySQLOptions{TLSCa: new("vault:#k")}})
		tests.AssertGRPCErrorRE(t, codes.InvalidArgument, "Invalid tls_ca", err)
	})

	t.Run("ServerSecretsFromVault", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)
		t.Cleanup(func() { secrets.Configure(nil, 0) })

		params := &models.CreateAgentParams{
			PMMAgentID: "A1", ServiceID: "S1", Username: "pmm", Password: "p",
			AgentPassword: "vault:secret/data/pmm#agent_password",
		}

		// PMM Server reads it, so it must be able to.
		_, err := models.CreateAgent(q, models.MySQLdExporterType, params)
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "Failed to read the agent_password: .*no Vault configured", err)

		secrets.Configure(mapSecrets{"secret/data/pmm#agent_password": "metrics-pw"}, time.Minute)
		agent, err := models.CreateAgent(q, models.MySQLdExporterType, params)
		require.NoError(t, err)
		agent, err = models.FindAgentByID(q, agent.AgentID)
		require.NoError(t, err)
		assert.Equal(t, "vault:secret/data/pmm#agent_password", agent.AgentPassword.Reveal(), "the reference is stored")

		_, err = changeAgent(q, agent.AgentID, &models.ChangeAgentParams{AgentPassword: new("vault:secret/data/pmm#missing")})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "Failed to read the agent_password", err)
	})

	t.Run("ChangeAgentRDSExporterRoleARNGateOnlyWhenRequestSetsIt", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		require.NoError(t, q.Insert(&models.Node{
			NodeID: "RN", NodeType: models.RemoteRDSNodeType, NodeName: "rds node for downgrade",
			Address: "rds.example.com", InstanceID: "rds-inst",
		}))
		pmmAgent := &models.Agent{
			AgentID: "PA", AgentType: models.PMMAgentType, RunsOnNodeID: new("RN"), Version: new("3.4.0"),
		}
		require.NoError(t, q.Insert(pmmAgent))

		roleARN := "arn:aws:iam::123456789012:role/pmm-monitoring"
		exporter, err := models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "PA", NodeID: "RN",
			AWSOptions: models.AWSOptions{AWSRoleARN: roleARN},
		})
		require.NoError(t, err)

		// The pmm-agent is downgraded after the exporter was saved with a role.
		pmmAgent.Version = new("3.3.1")
		require.NoError(t, q.Update(pmmAgent))

		// Changes that do not set a role ARN are not gated: the state updater withholds the exporter
		// from the old agent, and the user must still be able to disable or relabel it.
		changed, err := changeAgent(q, exporter.AgentID, &models.ChangeAgentParams{Enabled: new(false)})
		require.NoError(t, err)
		assert.True(t, changed.Disabled)
		assert.Equal(t, roleARN, changed.AWSOptions.AWSRoleARN)

		labels := map[string]string{"env": "test"}
		_, err = changeAgent(q, exporter.AgentID, &models.ChangeAgentParams{CustomLabels: &labels})
		require.NoError(t, err)

		// Setting a role ARN, even the same one, is gated.
		_, err = changeAgent(q, exporter.AgentID, &models.ChangeAgentParams{
			AWSOptions: &models.ChangeAWSOptions{AWSRoleARN: new(roleARN)},
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, "AWS IAM role assumption", err)

		// Clearing it is not, so the exporter can be moved to the host's ambient credentials.
		changed, err = changeAgent(q, exporter.AgentID, &models.ChangeAgentParams{
			AWSOptions: &models.ChangeAWSOptions{AWSRoleARN: new("")},
		})
		require.NoError(t, err)
		assert.Empty(t, changed.AWSOptions.AWSRoleARN)
	})

	t.Run("CreateAgentRDSExporterRequiresRemoteRDSNode", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		// A generic Node accepts any agent type, but an rds_exporter there has no region
		// and no DB instance identifier to scrape, so it is refused like any other bad
		// combination.
		_, err := models.CreateAgent(q, models.RDSExporterType, &models.CreateAgentParams{
			PMMAgentID: "A1",
			NodeID:     "N1",
		})
		tests.AssertGRPCErrorRE(t, codes.FailedPrecondition, `invalid combination of node type generic and agent type rds_exporter`, err)
	})

	t.Run("AgentsForNode", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAgents(q, models.AgentFilters{NodeID: "N1"})
		require.NoError(t, err)
		expected := []*models.Agent{
			{
				CreatedAt:     now,
				UpdatedAt:     now,
				Status:        models.AgentStatusUnknown,
				AgentID:       "A10",
				AgentType:     models.MongoDBExporterType,
				PMMAgentID:    new("A12"),
				RunsOnNodeID:  nil,
				NodeID:        new("N1"),
				ListenPort:    new(uint16(8200)),
				TLS:           true,
				TLSSkipVerify: true,
			},
			{
				CreatedAt:    now,
				UpdatedAt:    now,
				Status:       models.AgentStatusUnknown,
				AgentID:      "A11",
				AgentType:    models.NomadAgentType,
				PMMAgentID:   new("A12"),
				RunsOnNodeID: nil,
				NodeID:       new("N1"),
				ListenPort:   new(uint16(8201)),
				ExporterOptions: models.ExporterOptions{
					PushMetrics: true,
				},
			},
			{
				AgentID:      "A3",
				AgentType:    models.NodeExporterType,
				PMMAgentID:   pointer.ToStringOrNil("A1"),
				RunsOnNodeID: nil,
				CreatedAt:    now,
				UpdatedAt:    now,
				NodeID:       new("N1"),
				Status:       models.AgentStatusUnknown,
			},
			{
				AgentID:       "A7",
				AgentType:     "postgres_exporter",
				NodeID:        pointer.ToStringOrNil("N1"),
				PMMAgentID:    pointer.ToStringOrNil("A4"),
				CreatedAt:     now,
				UpdatedAt:     now,
				Status:        models.AgentStatusUnknown,
				ListenPort:    pointer.ToUint16OrNil(8200),
				TLS:           true,
				TLSSkipVerify: true,
				ExporterOptions: models.ExporterOptions{
					MetricsResolutions: &models.MetricsResolutions{
						HR: 1 * time.Minute,
						MR: 5 * time.Minute,
						LR: 15 * time.Minute,
					},
				},
				PostgreSQLOptions: models.PostgreSQLOptions{
					SSLCa:   "ssl_ca",
					SSLCert: "ssl_cert",
					SSLKey:  "ssl_key",
				},
			},
			{
				AgentID:       "A8",
				AgentType:     "mongodb_exporter",
				NodeID:        pointer.ToStringOrNil("N1"),
				PMMAgentID:    pointer.ToStringOrNil("A12"),
				CreatedAt:     now,
				UpdatedAt:     now,
				Status:        models.AgentStatusUnknown,
				ListenPort:    pointer.ToUint16OrNil(8200),
				TLS:           true,
				TLSSkipVerify: true,
				MongoDBOptions: models.MongoDBOptions{
					TLSCertificateKey:             "tls_certificate_key",
					TLSCertificateKeyFilePassword: "tls_certificate_key_file_password",
					TLSCa:                         "tls_ca",
					AuthenticationMechanism:       "authentication_mechanism",
					AuthenticationDatabase:        "authentication_database",
					StatsCollections:              nil,
					CollectionsLimit:              0, // no limit
				},
			},
			{
				AgentID:       "A9",
				AgentType:     "mongodb_exporter",
				NodeID:        pointer.ToStringOrNil("N1"),
				PMMAgentID:    pointer.ToStringOrNil("A12"),
				CreatedAt:     now,
				UpdatedAt:     now,
				Status:        models.AgentStatusUnknown,
				ListenPort:    pointer.ToUint16OrNil(8200),
				TLS:           true,
				TLSSkipVerify: true,
				MongoDBOptions: models.MongoDBOptions{
					TLSCertificateKey:             "tls_certificate_key",
					TLSCertificateKeyFilePassword: "tls_certificate_key_file_password",
					TLSCa:                         "tls_ca",
					AuthenticationMechanism:       "authentication_mechanism",
					AuthenticationDatabase:        "authentication_database",
					StatsCollections:              []string{"col1", "col2", "col3"},
					CollectionsLimit:              79014,
					EnableAllCollectors:           true,
				},
			},
		}
		assert.Equal(t, expected, agents)
	})

	t.Run("AgentsRunningByPMMAgent", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAgents(q, models.AgentFilters{PMMAgentID: "A1"})
		require.NoError(t, err)
		expected := []*models.Agent{{
			AgentID:      "A2",
			AgentType:    models.MySQLdExporterType,
			PMMAgentID:   pointer.ToStringOrNil("A1"),
			ServiceID:    new("S1"),
			RunsOnNodeID: nil,
			CreatedAt:    now,
			UpdatedAt:    now,
			Status:       models.AgentStatusUnknown,
		}, {
			AgentID:      "A3",
			AgentType:    models.NodeExporterType,
			PMMAgentID:   pointer.ToStringOrNil("A1"),
			NodeID:       new("N1"),
			RunsOnNodeID: nil,
			CreatedAt:    now,
			UpdatedAt:    now,
			Status:       models.AgentStatusUnknown,
		}}
		assert.Equal(t, expected, agents)
	})

	t.Run("AgentsRunningByPMMAgentAndType", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAgents(q, models.AgentFilters{PMMAgentID: "A1", AgentType: new(models.MySQLdExporterType)})
		require.NoError(t, err)
		expected := []*models.Agent{{
			AgentID:      "A2",
			AgentType:    models.MySQLdExporterType,
			PMMAgentID:   pointer.ToStringOrNil("A1"),
			ServiceID:    new("S1"),
			RunsOnNodeID: nil,
			CreatedAt:    now,
			UpdatedAt:    now,
			Status:       models.AgentStatusUnknown,
		}}
		assert.Equal(t, expected, agents)
	})

	t.Run("AgentsForService", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAgents(q, models.AgentFilters{ServiceID: "S1"})
		require.NoError(t, err)
		expected := []*models.Agent{{
			AgentID:      "A2",
			AgentType:    models.MySQLdExporterType,
			PMMAgentID:   pointer.ToStringOrNil("A1"),
			ServiceID:    new("S1"),
			RunsOnNodeID: nil,
			CreatedAt:    now,
			UpdatedAt:    now,
			Status:       models.AgentStatusUnknown,
		}}
		assert.Equal(t, expected, agents)

		agents, err = models.FindAgents(q, models.AgentFilters{ServiceID: "S1", AgentType: new(models.MySQLdExporterType)})
		require.NoError(t, err)
		expected = []*models.Agent{{
			AgentID:      "A2",
			AgentType:    models.MySQLdExporterType,
			PMMAgentID:   pointer.ToStringOrNil("A1"),
			ServiceID:    new("S1"),
			RunsOnNodeID: nil,
			CreatedAt:    now,
			UpdatedAt:    now,
			Status:       models.AgentStatusUnknown,
		}}
		assert.Equal(t, expected, agents)

		agents, err = models.FindAgents(q, models.AgentFilters{ServiceID: "S1", AgentType: new(models.MongoDBExporterType)})
		require.NoError(t, err)
		assert.Equal(t, []*models.Agent{}, agents)
	})

	t.Run("RemoveAgent", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agent, err := models.RemoveAgent(q, "", models.RemoveRestrict)
		assert.Nil(t, agent)
		tests.AssertGRPCError(t, status.New(codes.InvalidArgument, `Empty Agent ID.`), err)

		agent, err = models.RemoveAgent(q, models.PMMServerAgentID, models.RemoveRestrict)
		assert.Nil(t, agent)
		tests.AssertGRPCError(t, status.New(codes.PermissionDenied, `pmm-agent on PMM Server can't be removed.`), err)

		agent, err = models.RemoveAgent(q, "A0", models.RemoveRestrict)
		assert.Nil(t, agent)
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Agent with ID A0 not found.`), err)

		agent, err = models.RemoveAgent(q, "A1", models.RemoveRestrict)
		assert.Nil(t, agent)
		tests.AssertGRPCError(t, status.New(codes.FailedPrecondition, `pmm-agent with ID A1 has agents.`), err)

		expected := &models.Agent{
			AgentID:      "A1",
			AgentType:    models.PMMAgentType,
			RunsOnNodeID: new("N1"),
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		agent, err = models.RemoveAgent(q, "A1", models.RemoveCascade)
		assert.Equal(t, expected, agent)
		require.NoError(t, err)
		_, err = models.FindAgentByID(q, "A1")
		tests.AssertGRPCError(t, status.New(codes.NotFound, `Agent with ID A1 not found.`), err)
	})

	t.Run("FindPMMAgentsForNode", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindPMMAgentsRunningOnNode(q, "N1")
		require.NoError(t, err)
		assert.Equal(t, "A1", agents[0].AgentID)

		// find with non existing node.
		agents, err = models.FindPMMAgentsRunningOnNode(q, "X1")
		require.NoError(t, err)
		assert.Empty(t, agents)
	})

	t.Run("FindAgentsByOnNodeID", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAgents(q, models.AgentFilters{OnNodeID: "N1"})
		require.NoError(t, err)
		agentIDs := make([]string, len(agents))
		for i, agent := range agents {
			agentIDs[i] = agent.AgentID
			assert.True(t,
				pointer.GetString(agent.RunsOnNodeID) == "N1" || pointer.GetString(agent.NodeID) == "N1",
				"%s is on neither runs_on_node_id nor node_id of N1", agent.AgentID)
		}
		assert.Contains(t, agentIDs, "A1")    // a pmm-agent running on the Node
		assert.Contains(t, agentIDs, "A3")    // an exporter attached to the Node
		assert.Contains(t, agentIDs, "A7")    // attached to the Node, but started by a pmm-agent on N2
		assert.NotContains(t, agentIDs, "A2") // bound to a Service, not to the Node

		// NodeID alone can't answer this: it never matches the pmm-agent running on the Node.
		agents, err = models.FindAgents(q, models.AgentFilters{NodeID: "N1"})
		require.NoError(t, err)
		for _, agent := range agents {
			assert.NotEqual(t, "A1", agent.AgentID)
		}

		// Unlike NodeID, OnNodeID does not probe for the Node, so an unknown one is not an error.
		agents, err = models.FindAgents(q, models.AgentFilters{OnNodeID: "X1"})
		require.NoError(t, err)
		assert.Empty(t, agents)
	})

	t.Run("FindAgentsByPMMAgentIDs", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAgents(q, models.AgentFilters{PMMAgentIDs: []string{"A1"}})
		require.NoError(t, err)
		agentIDs := make([]string, len(agents))
		for i, agent := range agents {
			agentIDs[i] = agent.AgentID
		}
		assert.Equal(t, []string{"A2", "A3"}, agentIDs)

		agents, err = models.FindAgents(q, models.AgentFilters{PMMAgentIDs: []string{"A1", "A4"}})
		require.NoError(t, err)
		agentIDs = make([]string, len(agents))
		for i, agent := range agents {
			agentIDs[i] = agent.AgentID
		}
		assert.Equal(t, []string{"A2", "A3", "A5", "A6", "A7"}, agentIDs)

		// An empty slice is not a filter, so it matches everything - callers that build the list
		// dynamically have to check for that themselves.
		filtered, err := models.FindAgents(q, models.AgentFilters{PMMAgentIDs: nil})
		require.NoError(t, err)
		all, err := models.FindAgents(q, models.AgentFilters{})
		require.NoError(t, err)
		assert.Equal(t, all, filtered)
		assert.NotEmpty(t, filtered)
	})

	t.Run("FindPMMAgentsForServicesOnNode", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindPMMAgentsForServicesOnNode(q, "N1")
		require.NoError(t, err)
		t.Log(agents, err)
		assert.Equal(t, "A1", agents[0].AgentID)
	})

	t.Run("FindPMMAgentsForService", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindPMMAgentsForService(q, "S1")
		require.NoError(t, err)
		t.Log(agents, err)
		assert.Equal(t, "A1", agents[0].AgentID)

		// find with non existing service.
		_, err = models.FindPMMAgentsForService(q, "X1")
		require.Error(t, err)
	})

	t.Run("CreateExternalExporter", func(t *testing.T) {
		t.Run("Basic", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)
			agent, err := models.CreateExternalExporter(q, &models.CreateExternalExporterParams{
				RunsOnNodeID: "N1",
				ServiceID:    "S1",
				ListenPort:   9104,
			})
			require.NoError(t, err)
			assert.Equal(t, &models.Agent{
				AgentID:      agent.AgentID,
				AgentType:    models.ExternalExporterType,
				RunsOnNodeID: new("N1"),
				ServiceID:    new("S1"),
				ListenPort:   new(uint16(9104)),
				Status:       models.AgentStatusUnknown,
				ExporterOptions: models.ExporterOptions{
					MetricsPath:   "/metrics",
					MetricsScheme: "http",
				},
				CreatedAt: now,
				UpdatedAt: now,
			}, agent)
		})
		t.Run("Invalid listen port", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)
			agent, err := models.CreateExternalExporter(q, &models.CreateExternalExporterParams{
				RunsOnNodeID: "N1",
				ServiceID:    "S1",
			})
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, "Listen port should be between 1 and 65535."), err)
			require.Nil(t, agent)
		})
	})

	t.Run("TestFindPMMAgentsForVersion", func(t *testing.T) {
		l := logrus.WithField("component", "test")
		agentInvalid := &models.Agent{
			Version: new("invalid"),
		}
		agent260 := &models.Agent{
			Version: new("2.6.0"),
		}
		agent270 := &models.Agent{
			Version: new("2.7.0"),
		}
		agents := []*models.Agent{agentInvalid, agent260, agent270}

		result := models.FindPMMAgentsForVersion(l, agents, nil)
		assert.Equal(t, []*models.Agent{agentInvalid, agent260, agent270}, result)

		result = models.FindPMMAgentsForVersion(l, agents, version.MustParse("2.5.0"))
		assert.Equal(t, []*models.Agent{agent260, agent270}, result)

		result = models.FindPMMAgentsForVersion(l, agents, version.MustParse("2.7.0"))
		assert.Equal(t, []*models.Agent{agent270}, result)

		result = models.FindPMMAgentsForVersion(l, agents, version.MustParse("2.42.777"))
		assert.Empty(t, result)
	})

	t.Run("FindAgentsForScrapeConfig", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAgentsForScrapeConfig(q, new("A4"), true)
		require.NoError(t, err)
		assert.Equal(t, "A5", agents[0].AgentID)

		// find with empty response.
		agents, err = models.FindAgentsForScrapeConfig(q, new("A1"), true)
		assert.Empty(t, agents)
		require.NoError(t, err)

		// find all agents without push_metrics
		agents, err = models.FindAgentsForScrapeConfig(q, nil, false)
		assert.Len(t, agents, 5)
		assert.Equal(t, "A10", agents[0].AgentID)
		assert.Equal(t, "A8", agents[1].AgentID)
		assert.Equal(t, "A9", agents[2].AgentID)
		assert.Equal(t, "A6", agents[3].AgentID)
		assert.Equal(t, "A7", agents[4].AgentID)

		require.NoError(t, err)
	})

	t.Run("FindAllPMMAgentsIDs", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		agents, err := models.FindAllPMMAgentsIDs(q)
		require.NoError(t, err)
		require.Len(t, agents, 4, agents)
		assert.Equal(t, []string{"A1", "A12", "A4", models.PMMServerAgentID}, agents)
	})

	t.Run("FindAllAgentsWithoutNomad", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)
		agents, err := models.FindAgents(q, models.AgentFilters{IgnoreNomad: true, PMMAgentID: "A12"})
		require.NoError(t, err)
		require.Len(t, agents, 3)
		assert.Equal(t, "A10", agents[0].AgentID)
		assert.Equal(t, "A8", agents[1].AgentID)
		assert.Equal(t, "A9", agents[2].AgentID)
	})

	errIncompleteValkeyKeyPair := status.New(codes.InvalidArgument, "TLS certificate and key must both be provided.")

	const (
		valkeyServiceID       = "S2"
		valkeyExporterAgentID = "A14"
	)

	// insertValkeyService stores the service a Valkey exporter can attach to. The fixture set
	// above carries a MySQL one only, and CreateAgent refuses a mismatched pair.
	insertValkeyService := func(t *testing.T, q *reform.Querier) {
		t.Helper()

		row := models.Service{
			ServiceID:   valkeyServiceID,
			ServiceType: models.ValkeyServiceType,
			ServiceName: "Valkey Service on N1",
			NodeID:      "N1",
			Address:     new("127.0.0.1"),
			Port:        new(uint16(6379)),
		}
		require.NoError(t, q.Insert(&row))
	}

	// insertValkeyExporter stores a Valkey exporter row directly. CreateAgent now refuses a half
	// client key pair, so the shapes rows written before that validation hold cannot be reached
	// through it.
	insertValkeyExporter := func(t *testing.T, q *reform.Querier, options models.ValkeyOptions) {
		t.Helper()

		insertValkeyService(t, q)

		row := models.Agent{
			AgentID:       valkeyExporterAgentID,
			AgentType:     models.ValkeyExporterType,
			PMMAgentID:    new("A1"),
			ServiceID:     new(valkeyServiceID),
			ListenPort:    new(uint16(8200)),
			TLS:           true,
			ValkeyOptions: options,
		}
		require.NoError(t, q.Insert(&row))
	}

	t.Run("CreateAgentRejectsIncompleteValkeyKeyPair", func(t *testing.T) {
		// The material is validated as it is stored rather than as it is used, so the rule holds
		// with TLS off too and no row can reach the exporter in a shape it refuses to start on.
		for name, params := range map[string]*models.CreateAgentParams{
			"cert without key": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true,
				ValkeyOptions: models.ValkeyOptions{SSLCert: "cert-pem"},
			},
			"key without cert": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true,
				ValkeyOptions: models.ValkeyOptions{SSLKey: "key-pem"},
			},
			"cert without key beside a certificate authority": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true,
				ValkeyOptions: models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem"},
			},
			"key without cert beside a certificate authority": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true,
				ValkeyOptions: models.ValkeyOptions{SSLCa: "ca-pem", SSLKey: "key-pem"},
			},
			"cert without key and TLS disabled": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID,
				ValkeyOptions: models.ValkeyOptions{SSLCert: "cert-pem"},
			},
			"key without cert and TLS disabled": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID,
				ValkeyOptions: models.ValkeyOptions{SSLKey: "key-pem"},
			},
		} {
			t.Run(name, func(t *testing.T) {
				q, teardown := setup(t)
				defer teardown(t)

				insertValkeyService(t, q)

				agent, err := models.CreateAgent(q, models.ValkeyExporterType, params)
				tests.AssertGRPCError(t, errIncompleteValkeyKeyPair, err)
				require.Nil(t, agent)
			})
		}
	})

	t.Run("CreateAgentAcceptsValkeyMaterial", func(t *testing.T) {
		for name, params := range map[string]*models.CreateAgentParams{
			"no material": {PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true},
			"certificate authority alone": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true,
				ValkeyOptions: models.ValkeyOptions{SSLCa: "ca-pem"},
			},
			"complete pair without a certificate authority": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true,
				ValkeyOptions: models.ValkeyOptions{SSLCert: "cert-pem", SSLKey: "key-pem"},
			},
			"certificate authority and a complete pair": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID, TLS: true,
				ValkeyOptions: models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem", SSLKey: "key-pem"},
			},
			// A complete pair is stored and then ignored over a plaintext link; only half a pair
			// is refused, because only half a pair is unusable however it is later turned on.
			"complete pair with TLS disabled": {
				PMMAgentID: "A1", ServiceID: valkeyServiceID,
				ValkeyOptions: models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem", SSLKey: "key-pem"},
			},
		} {
			t.Run(name, func(t *testing.T) {
				q, teardown := setup(t)
				defer teardown(t)

				insertValkeyService(t, q)

				agent, err := models.CreateAgent(q, models.ValkeyExporterType, params)
				require.NoError(t, err)
				assert.Equal(t, params.ValkeyOptions, agent.ValkeyOptions)
			})
		}
	})

	// The merged row is what gets stored, so one half on its own is rejected whether it arrives
	// as an addition to a row that has neither half or as the removal of one half of a stored pair.
	t.Run("ChangeAgentRejectsIncompleteValkeyKeyPair", func(t *testing.T) {
		storedPair := models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem", SSLKey: "key-pem"}

		for name, tc := range map[string]struct {
			stored models.ValkeyOptions
			change models.ChangeValkeyOptions
		}{
			"cert added to a row with no key": {
				change: models.ChangeValkeyOptions{SSLCert: new("cert-pem")},
			},
			"key added to a row with no cert": {
				change: models.ChangeValkeyOptions{SSLKey: new("key-pem")},
			},
			"cert cleared on a stored pair": {
				stored: storedPair,
				change: models.ChangeValkeyOptions{SSLCert: new("")},
			},
			"key cleared on a stored pair": {
				stored: storedPair,
				change: models.ChangeValkeyOptions{SSLKey: new("")},
			},
		} {
			t.Run(name, func(t *testing.T) {
				q, teardown := setup(t)
				defer teardown(t)

				insertValkeyExporter(t, q, tc.stored)

				agent, err := changeAgent(q, valkeyExporterAgentID, &models.ChangeAgentParams{ValkeyOptions: &tc.change})
				tests.AssertGRPCError(t, errIncompleteValkeyKeyPair, err)
				require.Nil(t, agent)
			})
		}
	})

	// Dropping client authentication altogether is a supported change; it is dropping one half
	// of it that is not.
	t.Run("ChangeAgentClearsValkeyKeyPairAsAUnit", func(t *testing.T) {
		q, teardown := setup(t)
		defer teardown(t)

		insertValkeyExporter(t, q, models.ValkeyOptions{SSLCa: "ca-pem", SSLCert: "cert-pem", SSLKey: "key-pem"})

		agent, err := changeAgent(q, valkeyExporterAgentID, &models.ChangeAgentParams{
			ValkeyOptions: &models.ChangeValkeyOptions{SSLCert: new(""), SSLKey: new("")},
		})
		require.NoError(t, err)
		assert.Equal(t, models.ValkeyOptions{SSLCa: "ca-pem"}, agent.ValkeyOptions)
	})

	// Rows stored before this validation existed may hold half a pair, and ChangeValkeyExporter
	// always sends ValkeyOptions, so a change that leaves the pair alone must still go through -
	// otherwise such an agent could never be disabled, relabeled, or repaired.
	t.Run("ChangeAgentKeepsStoredIncompleteValkeyKeyPairEditable", func(t *testing.T) {
		for name, tc := range map[string]struct {
			stored models.ValkeyOptions
			repair models.ChangeValkeyOptions
		}{
			"cert without key": {
				stored: models.ValkeyOptions{SSLCert: "cert-pem"},
				repair: models.ChangeValkeyOptions{SSLKey: new("key-pem")},
			},
			"key without cert": {
				stored: models.ValkeyOptions{SSLKey: "key-pem"},
				repair: models.ChangeValkeyOptions{SSLCert: new("cert-pem")},
			},
		} {
			t.Run(name, func(t *testing.T) {
				q, teardown := setup(t)
				defer teardown(t)

				insertValkeyExporter(t, q, tc.stored)

				// Disabling the row is the change such an agent most needs to accept.
				agent, err := changeAgent(q, valkeyExporterAgentID, &models.ChangeAgentParams{
					Enabled:       new(false),
					ValkeyOptions: &models.ChangeValkeyOptions{},
				})
				require.NoError(t, err)
				assert.True(t, agent.Disabled)
				assert.Equal(t, tc.stored, agent.ValkeyOptions)

				// Replacing the certificate authority is a change to the other half of the
				// material, and leaves the stored pair as it was.
				agent, err = changeAgent(q, valkeyExporterAgentID, &models.ChangeAgentParams{
					ValkeyOptions: &models.ChangeValkeyOptions{SSLCa: new("ca-pem")},
				})
				require.NoError(t, err)
				assert.Equal(t, "ca-pem", agent.ValkeyOptions.SSLCa)
				assert.Equal(t, tc.stored.SSLCert, agent.ValkeyOptions.SSLCert)
				assert.Equal(t, tc.stored.SSLKey, agent.ValkeyOptions.SSLKey)

				agent, err = changeAgent(q, valkeyExporterAgentID, &models.ChangeAgentParams{ValkeyOptions: &tc.repair})
				require.NoError(t, err)
				assert.Equal(t, "cert-pem", agent.ValkeyOptions.SSLCert)
				assert.Equal(t, "key-pem", agent.ValkeyOptions.SSLKey)
			})
		}
	})

	t.Run("ChangeAgent", func(t *testing.T) {
		t.Run("ChangeBasicFields", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing enabled status
			agent, err := changeAgent(q, "A2", &models.ChangeAgentParams{
				Enabled: new(false),
			})
			require.NoError(t, err)
			assert.True(t, agent.Disabled) // Disabled should be true when Enabled is false

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			assert.True(t, persistedAgent.Disabled)

			// Change it back
			agent, err = changeAgent(q, "A2", &models.ChangeAgentParams{
				Enabled: new(true),
			})
			require.NoError(t, err)
			assert.False(t, agent.Disabled)

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			assert.False(t, persistedAgent.Disabled)
		})

		t.Run("ChangeCustomLabels", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Set custom labels
			customLabels := map[string]string{
				"environment": "test",
				"team":        "qa",
			}
			agent, err := changeAgent(q, "A2", &models.ChangeAgentParams{
				CustomLabels: &customLabels,
			})
			require.NoError(t, err)

			retrievedLabels, err := agent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, customLabels, retrievedLabels)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			persistedLabels, err := persistedAgent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, customLabels, persistedLabels)

			// Clear custom labels
			agent, err = changeAgent(q, "A2", &models.ChangeAgentParams{
				CustomLabels: new(make(map[string]string)),
			})
			require.NoError(t, err)

			retrievedLabels, err = agent.GetCustomLabels()
			require.NoError(t, err)
			assert.Empty(t, retrievedLabels)

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			persistedLabels, err = persistedAgent.GetCustomLabels()
			require.NoError(t, err)
			assert.Empty(t, persistedLabels)
		})

		t.Run("ChangeExporterOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing push metrics
			agent, err := changeAgent(q, "A5", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					PushMetrics: new(false),
				},
			})
			require.NoError(t, err)
			assert.False(t, agent.ExporterOptions.PushMetrics)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A5")
			require.NoError(t, err)
			assert.False(t, persistedAgent.ExporterOptions.PushMetrics)

			// Test changing disabled collectors
			disabledCollectors := []string{"collector1", "collector2"}
			agent, err = changeAgent(q, "A5", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					DisabledCollectors: disabledCollectors,
				},
			})
			require.NoError(t, err)
			assert.Equal(t, disabledCollectors, []string(agent.ExporterOptions.DisabledCollectors))

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A5")
			require.NoError(t, err)
			assert.Equal(t, disabledCollectors, []string(persistedAgent.ExporterOptions.DisabledCollectors))

			// Test changing expose exporter
			agent, err = changeAgent(q, "A5", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					ExposeExporter: new(true),
				},
			})
			require.NoError(t, err)
			assert.True(t, agent.ExporterOptions.ExposeExporter)

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A5")
			require.NoError(t, err)
			assert.True(t, persistedAgent.ExporterOptions.ExposeExporter)

			// Test changing metrics scheme and path
			agent, err = changeAgent(q, "A5", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					MetricsScheme: new("https"),
					MetricsPath:   new("/custom-metrics"),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, "https", agent.ExporterOptions.MetricsScheme)
			assert.Equal(t, "/custom-metrics", agent.ExporterOptions.MetricsPath)

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A5")
			require.NoError(t, err)
			assert.Equal(t, "https", persistedAgent.ExporterOptions.MetricsScheme)
			assert.Equal(t, "/custom-metrics", persistedAgent.ExporterOptions.MetricsPath)
		})

		t.Run("ChangeKeepsConnectionTimeoutWhenOmitted", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			_, err := changeAgent(q, "A5", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					ConnectionTimeout: new(7 * time.Second),
				},
			})
			require.NoError(t, err)

			_, err = changeAgent(q, "A5", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					ExposeExporter: new(true),
				},
			})
			require.NoError(t, err)

			persistedAgent, err := models.FindAgentByID(q, "A5")
			require.NoError(t, err)
			assert.Equal(t, new(7*time.Second), persistedAgent.ExporterOptions.ConnectionTimeout)

			_, err = changeAgent(q, "A5", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					ConnectionTimeout: new(time.Duration(0)),
				},
			})
			require.NoError(t, err)

			persistedAgent, err = models.FindAgentByID(q, "A5")
			require.NoError(t, err)
			assert.Nil(t, persistedAgent.ExporterOptions.ConnectionTimeout)
		})

		t.Run("ChangeMetricsResolutions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing metrics resolutions
			agent, err := changeAgent(q, "A7", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					MetricsResolutions: &models.ChangeMetricsResolutionsParams{
						HR: new(30 * time.Second),
						MR: new(2 * time.Minute),
						LR: new(10 * time.Minute),
					},
				},
			})
			require.NoError(t, err)
			assert.Equal(t, 30*time.Second, agent.ExporterOptions.MetricsResolutions.HR)
			assert.Equal(t, 2*time.Minute, agent.ExporterOptions.MetricsResolutions.MR)
			assert.Equal(t, 10*time.Minute, agent.ExporterOptions.MetricsResolutions.LR)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.Equal(t, 30*time.Second, persistedAgent.ExporterOptions.MetricsResolutions.HR)
			assert.Equal(t, 2*time.Minute, persistedAgent.ExporterOptions.MetricsResolutions.MR)
			assert.Equal(t, 10*time.Minute, persistedAgent.ExporterOptions.MetricsResolutions.LR)

			// Test clearing all metrics resolutions (should set to nil)
			agent, err = changeAgent(q, "A7", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					MetricsResolutions: &models.ChangeMetricsResolutionsParams{
						HR: new(time.Duration(0)),
						MR: new(time.Duration(0)),
						LR: new(time.Duration(0)),
					},
				},
			})
			require.NoError(t, err)
			assert.Nil(t, agent.ExporterOptions.MetricsResolutions)

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.Nil(t, persistedAgent.ExporterOptions.MetricsResolutions)
		})

		t.Run("ChangeConnectionFields", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing username and password
			agent, err := changeAgent(q, "A2", &models.ChangeAgentParams{
				Username:      new("new_user"),
				Password:      new("new_password"),
				AgentPassword: new("agent_pass"),
			})
			require.NoError(t, err)
			assert.Equal(t, "new_user", agent.Username.Reveal())
			assert.Equal(t, "new_password", agent.Password.Reveal())
			assert.Equal(t, "agent_pass", agent.AgentPassword.Reveal())

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			assert.Equal(t, "new_user", persistedAgent.Username.Reveal())
			assert.Equal(t, "new_password", persistedAgent.Password.Reveal())
			assert.Equal(t, "agent_pass", persistedAgent.AgentPassword.Reveal())
		})

		t.Run("ChangePostgreSQLOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing PostgreSQL options
			agent, err := changeAgent(q, "A7", &models.ChangeAgentParams{
				PostgreSQLOptions: &models.ChangePostgreSQLOptions{
					SSLCa:                  new("new_ca"),
					SSLCert:                new("new_cert"),
					SSLKey:                 new("new_key"),
					AutoDiscoveryLimit:     new(int32(100)),
					MaxExporterConnections: new(int32(5)),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, "new_ca", agent.PostgreSQLOptions.SSLCa)
			assert.Equal(t, "new_cert", agent.PostgreSQLOptions.SSLCert)
			assert.Equal(t, "new_key", agent.PostgreSQLOptions.SSLKey)
			assert.Equal(t, int32(100), pointer.GetInt32(agent.PostgreSQLOptions.AutoDiscoveryLimit))
			assert.Equal(t, int32(5), agent.PostgreSQLOptions.MaxExporterConnections)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.Equal(t, "new_ca", persistedAgent.PostgreSQLOptions.SSLCa)
			assert.Equal(t, "new_cert", persistedAgent.PostgreSQLOptions.SSLCert)
			assert.Equal(t, "new_key", persistedAgent.PostgreSQLOptions.SSLKey)
			assert.Equal(t, int32(100), pointer.GetInt32(persistedAgent.PostgreSQLOptions.AutoDiscoveryLimit))
			assert.Equal(t, int32(5), persistedAgent.PostgreSQLOptions.MaxExporterConnections)
		})

		t.Run("ChangeMongoDBOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing MongoDB options
			statsCollections := []string{"stats1", "stats2"}
			agent, err := changeAgent(q, "A8", &models.ChangeAgentParams{
				MongoDBOptions: &models.ChangeMongoDBOptions{
					TLSCertificateKey:              new("new_cert_key"),
					TLSCertificateKeyFilePassword:  new("new_password"),
					TLSCa:                          new("new_ca"),
					AuthenticationMechanism:        new("SCRAM-SHA-256"),
					AuthenticationDatabase:         new("admin"),
					StatsCollections:               statsCollections,
					CollectionsLimit:               new(int32(500)),
					EnableAllCollectors:            new(false),
					EnableDiagnosticDataHistograms: new(true),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, "new_cert_key", agent.MongoDBOptions.TLSCertificateKey)
			assert.Equal(t, "new_password", agent.MongoDBOptions.TLSCertificateKeyFilePassword)
			assert.Equal(t, "new_ca", agent.MongoDBOptions.TLSCa)
			assert.Equal(t, "SCRAM-SHA-256", agent.MongoDBOptions.AuthenticationMechanism)
			assert.Equal(t, "admin", agent.MongoDBOptions.AuthenticationDatabase)
			assert.Equal(t, statsCollections, agent.MongoDBOptions.StatsCollections)
			assert.Equal(t, int32(500), agent.MongoDBOptions.CollectionsLimit)
			assert.False(t, agent.MongoDBOptions.EnableAllCollectors)
			assert.True(t, agent.MongoDBOptions.EnableDiagnosticDataHistograms)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A8")
			require.NoError(t, err)
			assert.Equal(t, "new_cert_key", persistedAgent.MongoDBOptions.TLSCertificateKey)
			assert.Equal(t, "new_password", persistedAgent.MongoDBOptions.TLSCertificateKeyFilePassword)
			assert.Equal(t, "new_ca", persistedAgent.MongoDBOptions.TLSCa)
			assert.Equal(t, "SCRAM-SHA-256", persistedAgent.MongoDBOptions.AuthenticationMechanism)
			assert.Equal(t, "admin", persistedAgent.MongoDBOptions.AuthenticationDatabase)
			assert.Equal(t, statsCollections, persistedAgent.MongoDBOptions.StatsCollections)
			assert.Equal(t, int32(500), persistedAgent.MongoDBOptions.CollectionsLimit)
			assert.False(t, persistedAgent.MongoDBOptions.EnableAllCollectors)
			assert.True(t, persistedAgent.MongoDBOptions.EnableDiagnosticDataHistograms)
		})

		t.Run("ChangeQANOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing QAN options
			agent, err := changeAgent(q, "A7", &models.ChangeAgentParams{
				QANOptions: &models.ChangeQANOptions{
					MaxQueryLength:          new(int32(2048)),
					QueryExamplesDisabled:   new(true),
					CommentsParsingDisabled: new(false),
					MaxQueryLogSize:         new(int64(1024000)),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, int32(2048), agent.QANOptions.MaxQueryLength)
			assert.True(t, agent.QANOptions.QueryExamplesDisabled)
			assert.False(t, agent.QANOptions.CommentsParsingDisabled)
			assert.Equal(t, int64(1024000), agent.QANOptions.MaxQueryLogSize)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.Equal(t, int32(2048), persistedAgent.QANOptions.MaxQueryLength)
			assert.True(t, persistedAgent.QANOptions.QueryExamplesDisabled)
			assert.False(t, persistedAgent.QANOptions.CommentsParsingDisabled)
			assert.Equal(t, int64(1024000), persistedAgent.QANOptions.MaxQueryLogSize)
		})

		t.Run("ChangeAWSOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Create an AWS RDS Exporter for testing
			awsAgent := &models.Agent{
				AgentID:      "AWS1",
				AgentType:    models.RDSExporterType,
				PMMAgentID:   new("A1"),
				RunsOnNodeID: nil,
				NodeID:       new("N1"),
				AWSOptions: models.AWSOptions{
					AWSAccessKey:               "old-access-key",
					AWSSecretKey:               "old-secret-key",
					RDSBasicMetricsDisabled:    false,
					RDSEnhancedMetricsDisabled: false,
				},
				CreatedAt: now,
				UpdatedAt: now,
			}
			err := q.Insert(awsAgent)
			require.NoError(t, err)

			// Test changing AWS options
			agent, err := changeAgent(q, "AWS1", &models.ChangeAgentParams{
				AWSOptions: &models.ChangeAWSOptions{
					AWSAccessKey:               new("new-access-key"),
					AWSSecretKey:               new("new-secret-key"),
					RDSBasicMetricsDisabled:    new(true),
					RDSEnhancedMetricsDisabled: new(true),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, "new-access-key", agent.AWSOptions.AWSAccessKey)
			assert.Equal(t, "new-secret-key", agent.AWSOptions.AWSSecretKey)
			assert.True(t, agent.AWSOptions.RDSBasicMetricsDisabled)
			assert.True(t, agent.AWSOptions.RDSEnhancedMetricsDisabled)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "AWS1")
			require.NoError(t, err)
			assert.Equal(t, "new-access-key", persistedAgent.AWSOptions.AWSAccessKey)
			assert.Equal(t, "new-secret-key", persistedAgent.AWSOptions.AWSSecretKey)
			assert.True(t, persistedAgent.AWSOptions.RDSBasicMetricsDisabled)
			assert.True(t, persistedAgent.AWSOptions.RDSEnhancedMetricsDisabled)
		})

		t.Run("ChangeMySQLOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Create a MySQL Exporter for testing
			mysqlAgent := &models.Agent{
				AgentID:      "MYSQL1",
				AgentType:    models.MySQLdExporterType,
				PMMAgentID:   new("A1"),
				RunsOnNodeID: nil,
				ServiceID:    new("S1"),
				MySQLOptions: models.MySQLOptions{
					TLSCa:                          "old-ca",
					TLSCert:                        "old-cert",
					TLSKey:                         "old-key",
					TableCountTablestatsGroupLimit: 100,
				},
				CreatedAt: now,
				UpdatedAt: now,
			}
			err := q.Insert(mysqlAgent)
			require.NoError(t, err)

			// Test changing MySQL options
			agent, err := changeAgent(q, "MYSQL1", &models.ChangeAgentParams{
				MySQLOptions: &models.ChangeMySQLOptions{
					TLSCa:                          new("new-mysql-ca"),
					TLSCert:                        new("new-mysql-cert"),
					TLSKey:                         new("new-mysql-key"),
					TableCountTablestatsGroupLimit: new(int32(200)),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, "new-mysql-ca", agent.MySQLOptions.TLSCa)
			assert.Equal(t, "new-mysql-cert", agent.MySQLOptions.TLSCert)
			assert.Equal(t, "new-mysql-key", agent.MySQLOptions.TLSKey)
			assert.Equal(t, int32(200), agent.MySQLOptions.TableCountTablestatsGroupLimit)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "MYSQL1")
			require.NoError(t, err)
			assert.Equal(t, "new-mysql-ca", persistedAgent.MySQLOptions.TLSCa)
			assert.Equal(t, "new-mysql-cert", persistedAgent.MySQLOptions.TLSCert)
			assert.Equal(t, "new-mysql-key", persistedAgent.MySQLOptions.TLSKey)
			assert.Equal(t, int32(200), persistedAgent.MySQLOptions.TableCountTablestatsGroupLimit)
		})

		t.Run("ChangeValkeyOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Create a Valkey Exporter for testing
			valkeyAgent := &models.Agent{
				AgentID:      "VALKEY1",
				AgentType:    models.ExternalExporterType, // Using external exporter type for Valkey
				PMMAgentID:   new("A1"),
				RunsOnNodeID: nil,
				NodeID:       new("N1"),
				ValkeyOptions: models.ValkeyOptions{
					SSLCa:   "old-valkey-ca",
					SSLCert: "old-valkey-cert",
					SSLKey:  "old-valkey-key",
				},
				CreatedAt: now,
				UpdatedAt: now,
			}
			err := q.Insert(valkeyAgent)
			require.NoError(t, err)

			// Test changing Valkey options
			agent, err := changeAgent(q, "VALKEY1", &models.ChangeAgentParams{
				ValkeyOptions: &models.ChangeValkeyOptions{
					SSLCa:   new("new-valkey-ca"),
					SSLCert: new("new-valkey-cert"),
					SSLKey:  new("new-valkey-key"),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, "new-valkey-ca", agent.ValkeyOptions.SSLCa)
			assert.Equal(t, "new-valkey-cert", agent.ValkeyOptions.SSLCert)
			assert.Equal(t, "new-valkey-key", agent.ValkeyOptions.SSLKey)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "VALKEY1")
			require.NoError(t, err)
			assert.Equal(t, "new-valkey-ca", persistedAgent.ValkeyOptions.SSLCa)
			assert.Equal(t, "new-valkey-cert", persistedAgent.ValkeyOptions.SSLCert)
			assert.Equal(t, "new-valkey-key", persistedAgent.ValkeyOptions.SSLKey)
		})

		t.Run("ChangeTLSFields", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing TLS fields
			agent, err := changeAgent(q, "A7", &models.ChangeAgentParams{
				TLS:           new(false),
				TLSSkipVerify: new(false),
			})
			require.NoError(t, err)
			assert.False(t, agent.TLS)
			assert.False(t, agent.TLSSkipVerify)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.False(t, persistedAgent.TLS)
			assert.False(t, persistedAgent.TLSSkipVerify)
		})

		t.Run("ChangeLogLevel", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing log level
			agent, err := changeAgent(q, "A2", &models.ChangeAgentParams{
				LogLevel: new("debug"),
			})
			require.NoError(t, err)
			assert.Equal(t, "debug", pointer.GetString(agent.LogLevel))

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			assert.Equal(t, "debug", pointer.GetString(persistedAgent.LogLevel))
		})

		t.Run("ChangeListenPort", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing listen port (for external exporter)
			agent, err := changeAgent(q, "A5", &models.ChangeAgentParams{
				ListenPort: new(uint32(9999)),
			})
			require.NoError(t, err)
			assert.Equal(t, uint16(9999), pointer.GetUint16(agent.ListenPort))

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A5")
			require.NoError(t, err)
			assert.Equal(t, uint16(9999), pointer.GetUint16(persistedAgent.ListenPort))
		})

		t.Run("InvalidAgentID", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test with non-existent agent ID
			_, err := changeAgent(q, "INVALID", &models.ChangeAgentParams{
				Enabled: new(false),
			})
			tests.AssertGRPCError(t, status.New(codes.NotFound, "Agent with ID INVALID not found."), err)
		})

		t.Run("ChangeAzureOptions", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Create an Azure Database Exporter for testing
			azureAgent := &models.Agent{
				AgentID:      "AZURE1",
				AgentType:    models.AzureDatabaseExporterType,
				PMMAgentID:   new("A1"),
				RunsOnNodeID: nil,
				NodeID:       new("N1"),
				AzureOptions: models.AzureOptions{
					SubscriptionID: "old-subscription",
					ClientID:       "old-client-id",
					ClientSecret:   "old-secret",
					TenantID:       "old-tenant",
					ResourceGroup:  "old-group",
				},
				CreatedAt: now,
				UpdatedAt: now,
			}
			err := q.Insert(azureAgent)
			require.NoError(t, err)

			// Test changing Azure options
			agent, err := changeAgent(q, "AZURE1", &models.ChangeAgentParams{
				AzureOptions: &models.ChangeAzureOptions{
					SubscriptionID: new("new-subscription"),
					ClientID:       new("new-client-id"),
					ClientSecret:   new("new-secret"),
					TenantID:       new("new-tenant"),
					ResourceGroup:  new("new-group"),
				},
			})
			require.NoError(t, err)
			assert.Equal(t, "new-subscription", agent.AzureOptions.SubscriptionID)
			assert.Equal(t, "new-client-id", agent.AzureOptions.ClientID)
			assert.Equal(t, "new-secret", agent.AzureOptions.ClientSecret)
			assert.Equal(t, "new-tenant", agent.AzureOptions.TenantID)
			assert.Equal(t, "new-group", agent.AzureOptions.ResourceGroup)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "AZURE1")
			require.NoError(t, err)
			assert.Equal(t, "new-subscription", persistedAgent.AzureOptions.SubscriptionID)
			assert.Equal(t, "new-client-id", persistedAgent.AzureOptions.ClientID)
			assert.Equal(t, "new-secret", persistedAgent.AzureOptions.ClientSecret)
			assert.Equal(t, "new-tenant", persistedAgent.AzureOptions.TenantID)
			assert.Equal(t, "new-group", persistedAgent.AzureOptions.ResourceGroup)
		})

		t.Run("ChangeMultipleFields", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing multiple fields at once
			customLabels := map[string]string{"env": "prod"}
			agent, err := changeAgent(q, "A2", &models.ChangeAgentParams{
				Enabled:      new(false),
				Username:     new("multi_user"),
				Password:     new("multi_pass"),
				CustomLabels: &customLabels,
				ExporterOptions: &models.ChangeExporterOptions{
					PushMetrics: new(true),
				},
			})
			require.NoError(t, err)

			assert.True(t, agent.Disabled)
			assert.Equal(t, "multi_user", agent.Username.Reveal())
			assert.Equal(t, "multi_pass", agent.Password.Reveal())
			assert.True(t, agent.ExporterOptions.PushMetrics)

			retrievedLabels, err := agent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, customLabels, retrievedLabels)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			assert.True(t, persistedAgent.Disabled)
			assert.Equal(t, "multi_user", persistedAgent.Username.Reveal())
			assert.Equal(t, "multi_pass", persistedAgent.Password.Reveal())
			assert.True(t, persistedAgent.ExporterOptions.PushMetrics)

			persistedLabels, err := persistedAgent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, customLabels, persistedLabels)
		})

		t.Run("UnspecifiedFieldsRemainUnchanged", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// First, set up agent A7 (PostgreSQL exporter) with some initial values
			initialCustomLabels := map[string]string{"initial": "value", "env": "test"}
			_, err := changeAgent(q, "A7", &models.ChangeAgentParams{
				Username:     new("initial_user"),
				Password:     new("initial_pass"),
				CustomLabels: &initialCustomLabels,
				LogLevel:     new("info"),
				ExporterOptions: &models.ChangeExporterOptions{
					PushMetrics:    new(true),
					ExposeExporter: new(true),
				},
				PostgreSQLOptions: &models.ChangePostgreSQLOptions{
					AutoDiscoveryLimit:     new(int32(200)),
					MaxExporterConnections: new(int32(10)),
				},
			})
			require.NoError(t, err)

			// Verify initial state
			initialAgent, err := models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.Equal(t, "initial_user", initialAgent.Username.Reveal())
			assert.Equal(t, "initial_pass", initialAgent.Password.Reveal())
			assert.Equal(t, "info", pointer.GetString(initialAgent.LogLevel))
			assert.True(t, initialAgent.ExporterOptions.PushMetrics)
			assert.True(t, initialAgent.ExporterOptions.ExposeExporter)
			assert.Equal(t, int32(200), pointer.GetInt32(initialAgent.PostgreSQLOptions.AutoDiscoveryLimit))
			assert.Equal(t, int32(10), initialAgent.PostgreSQLOptions.MaxExporterConnections)

			initialLabels, err := initialAgent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, initialCustomLabels, initialLabels)

			// Now change only the username - all other fields should remain unchanged
			agent, err := changeAgent(q, "A7", &models.ChangeAgentParams{
				Username: new("changed_user"),
			})
			require.NoError(t, err)

			// Verify that only username changed
			assert.Equal(t, "changed_user", agent.Username.Reveal())
			// All other fields should remain unchanged
			assert.Equal(t, "initial_pass", agent.Password.Reveal())
			assert.Equal(t, "info", pointer.GetString(agent.LogLevel))
			assert.True(t, agent.ExporterOptions.PushMetrics)
			assert.True(t, agent.ExporterOptions.ExposeExporter)
			assert.Equal(t, int32(200), pointer.GetInt32(agent.PostgreSQLOptions.AutoDiscoveryLimit))
			assert.Equal(t, int32(10), agent.PostgreSQLOptions.MaxExporterConnections)

			// Verify persistence in database
			persistedAgent, err := models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.Equal(t, "changed_user", persistedAgent.Username.Reveal())
			assert.Equal(t, "initial_pass", persistedAgent.Password.Reveal())
			assert.Equal(t, "info", pointer.GetString(persistedAgent.LogLevel))
			assert.True(t, persistedAgent.ExporterOptions.PushMetrics)
			assert.True(t, persistedAgent.ExporterOptions.ExposeExporter)
			assert.Equal(t, int32(200), pointer.GetInt32(persistedAgent.PostgreSQLOptions.AutoDiscoveryLimit))
			assert.Equal(t, int32(10), persistedAgent.PostgreSQLOptions.MaxExporterConnections)

			// Custom labels should also remain unchanged
			persistedLabels, err := persistedAgent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, initialCustomLabels, persistedLabels)

			// Test changing only exporter options - other fields should remain unchanged
			agent, err = changeAgent(q, "A7", &models.ChangeAgentParams{
				ExporterOptions: &models.ChangeExporterOptions{
					PushMetrics: new(false), // Change this
					// Don't specify ExposeExporter - it should remain true
				},
			})
			require.NoError(t, err)

			// Verify that only PushMetrics changed, ExposeExporter remains true
			assert.False(t, agent.ExporterOptions.PushMetrics)   // Changed
			assert.True(t, agent.ExporterOptions.ExposeExporter) // Unchanged
			// Other fields should still be unchanged
			assert.Equal(t, "changed_user", agent.Username.Reveal())
			assert.Equal(t, "initial_pass", agent.Password.Reveal())
			assert.Equal(t, "info", pointer.GetString(agent.LogLevel))

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.False(t, persistedAgent.ExporterOptions.PushMetrics)   // Changed
			assert.True(t, persistedAgent.ExporterOptions.ExposeExporter) // Unchanged
			assert.Equal(t, "changed_user", persistedAgent.Username.Reveal())
			assert.Equal(t, "initial_pass", persistedAgent.Password.Reveal())
			assert.Equal(t, "info", pointer.GetString(persistedAgent.LogLevel))

			// Test changing only PostgreSQL options - other fields should remain unchanged
			agent, err = changeAgent(q, "A7", &models.ChangeAgentParams{
				PostgreSQLOptions: &models.ChangePostgreSQLOptions{
					AutoDiscoveryLimit: new(int32(500)), // Change this
					// Don't specify MaxExporterConnections - it should remain 10
				},
			})
			require.NoError(t, err)

			// Verify that only AutoDiscoveryLimit changed
			assert.Equal(t, int32(500), pointer.GetInt32(agent.PostgreSQLOptions.AutoDiscoveryLimit)) // Changed
			assert.Equal(t, int32(10), agent.PostgreSQLOptions.MaxExporterConnections)                // Unchanged

			// Verify persistence in database
			persistedAgent, err = models.FindAgentByID(q, "A7")
			require.NoError(t, err)
			assert.Equal(t, int32(500), pointer.GetInt32(persistedAgent.PostgreSQLOptions.AutoDiscoveryLimit)) // Changed
			assert.Equal(t, int32(10), persistedAgent.PostgreSQLOptions.MaxExporterConnections)                // Unchanged
		})

		t.Run("ChangeAllFields", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			// Test changing ALL possible fields at once for a PostgreSQL exporter (A7)
			// This is the most comprehensive test to ensure the function handles complex scenarios

			customLabels := map[string]string{
				"environment": "production",
				"team":        "platform",
				"region":      "us-west-2",
				"service":     "core-db",
			}

			disabledCollectors := []string{"stat_database", "stat_bgwriter", "stat_wal"}
			mongoCollections := []string{"users", "orders", "products"}

			changeParams := &models.ChangeAgentParams{
				// Basic fields
				Enabled:       new(false),
				Username:      new("comprehensive_user"),
				Password:      new("comprehensive_password"),
				AgentPassword: new("comprehensive_agent_password"),
				LogLevel:      new("debug"),
				TLS:           new(false),
				TLSSkipVerify: new(false),
				ListenPort:    new(uint32(9090)),

				// Custom labels
				CustomLabels: &customLabels,

				// Exporter options
				ExporterOptions: &models.ChangeExporterOptions{
					PushMetrics:        new(true),
					DisabledCollectors: disabledCollectors,
					ExposeExporter:     new(true),
					MetricsScheme:      new("https"),
					MetricsPath:        new("/custom-metrics"),
					MetricsResolutions: &models.ChangeMetricsResolutionsParams{
						HR: new(15 * time.Second),
						MR: new(90 * time.Second),
						LR: new(8 * time.Minute),
					},
				},

				// QAN options
				QANOptions: &models.ChangeQANOptions{
					MaxQueryLength:          new(int32(4096)),
					QueryExamplesDisabled:   new(false),
					CommentsParsingDisabled: new(true),
					MaxQueryLogSize:         new(int64(2048000)),
				},

				// AWS options
				AWSOptions: &models.ChangeAWSOptions{
					AWSAccessKey:               new("comprehensive-aws-key"),
					AWSSecretKey:               new("comprehensive-aws-secret"),
					RDSBasicMetricsDisabled:    new(true),
					RDSEnhancedMetricsDisabled: new(false),
				},

				// Azure options
				AzureOptions: &models.ChangeAzureOptions{
					SubscriptionID: new("comprehensive-subscription"),
					ClientID:       new("comprehensive-client-id"),
					ClientSecret:   new("comprehensive-client-secret"),
					TenantID:       new("comprehensive-tenant"),
					ResourceGroup:  new("comprehensive-resource-group"),
				},

				// MongoDB options
				MongoDBOptions: &models.ChangeMongoDBOptions{
					TLSCertificateKey:              new("comprehensive-mongo-cert-key"),
					TLSCertificateKeyFilePassword:  new("comprehensive-mongo-password"),
					TLSCa:                          new("comprehensive-mongo-ca"),
					AuthenticationMechanism:        new("SCRAM-SHA-256"),
					AuthenticationDatabase:         new("admin"),
					StatsCollections:               mongoCollections,
					CollectionsLimit:               new(int32(1000)),
					EnableAllCollectors:            new(true),
					EnableDiagnosticDataHistograms: new(true),
				},

				// MySQL options
				MySQLOptions: &models.ChangeMySQLOptions{
					TLSCa:                          new("comprehensive-mysql-ca"),
					TLSCert:                        new("comprehensive-mysql-cert"),
					TLSKey:                         new("comprehensive-mysql-key"),
					TableCountTablestatsGroupLimit: new(int32(500)),
				},

				// PostgreSQL-specific options
				PostgreSQLOptions: &models.ChangePostgreSQLOptions{
					SSLCa:                  new("comprehensive-ca-cert"),
					SSLCert:                new("comprehensive-ssl-cert"),
					SSLKey:                 new("comprehensive-ssl-key"),
					AutoDiscoveryLimit:     new(int32(150)),
					MaxExporterConnections: new(int32(8)),
				},

				// Valkey options
				ValkeyOptions: &models.ChangeValkeyOptions{
					SSLCa:   new("comprehensive-valkey-ca"),
					SSLCert: new("comprehensive-valkey-cert"),
					SSLKey:  new("comprehensive-valkey-key"),
				},
			}

			agent, err := changeAgent(q, "A7", changeParams)
			require.NoError(t, err)

			// Build expected agent structure for comparison
			expectedAgent := &models.Agent{
				// Copy basic fields from actual agent (timestamps, IDs, etc. should remain the same)
				AgentID:    agent.AgentID,
				AgentType:  agent.AgentType,
				PMMAgentID: agent.PMMAgentID,
				NodeID:     agent.NodeID,
				ServiceID:  agent.ServiceID,
				CreatedAt:  agent.CreatedAt,
				UpdatedAt:  agent.UpdatedAt,
				Status:     agent.Status,

				// Fields that should be changed
				Disabled:      true, // Enabled=false means Disabled=true
				Username:      new(models.AgentUsername("comprehensive_user")),
				Password:      new(models.AgentPassword("comprehensive_password")),
				AgentPassword: new(models.AgentAgentPassword("comprehensive_agent_password")),
				LogLevel:      new("debug"),
				TLS:           false,
				TLSSkipVerify: false,
				ListenPort:    new(uint16(9090)),

				ExporterOptions: models.ExporterOptions{
					PushMetrics:        true,
					DisabledCollectors: disabledCollectors,
					ExposeExporter:     true,
					MetricsScheme:      "https",
					MetricsPath:        "/custom-metrics",
					MetricsResolutions: &models.MetricsResolutions{
						HR: 15 * time.Second,
						MR: 90 * time.Second,
						LR: 8 * time.Minute,
					},
				},

				QANOptions: models.QANOptions{
					MaxQueryLength:          4096,
					QueryExamplesDisabled:   false,
					CommentsParsingDisabled: true,
					MaxQueryLogSize:         2048000,
				},

				AWSOptions: models.AWSOptions{
					AWSAccessKey:               "comprehensive-aws-key",
					AWSSecretKey:               "comprehensive-aws-secret",
					RDSBasicMetricsDisabled:    true,
					RDSEnhancedMetricsDisabled: false,
				},

				AzureOptions: models.AzureOptions{
					SubscriptionID: "comprehensive-subscription",
					ClientID:       "comprehensive-client-id",
					ClientSecret:   "comprehensive-client-secret",
					TenantID:       "comprehensive-tenant",
					ResourceGroup:  "comprehensive-resource-group",
				},

				MongoDBOptions: models.MongoDBOptions{
					TLSCertificateKey:              "comprehensive-mongo-cert-key",
					TLSCertificateKeyFilePassword:  "comprehensive-mongo-password",
					TLSCa:                          "comprehensive-mongo-ca",
					AuthenticationMechanism:        "SCRAM-SHA-256",
					AuthenticationDatabase:         "admin",
					StatsCollections:               mongoCollections,
					CollectionsLimit:               1000,
					EnableAllCollectors:            true,
					EnableDiagnosticDataHistograms: true,
				},

				MySQLOptions: models.MySQLOptions{
					TLSCa:                          "comprehensive-mysql-ca",
					TLSCert:                        "comprehensive-mysql-cert",
					TLSKey:                         "comprehensive-mysql-key",
					TableCountTablestatsGroupLimit: 500,
				},

				PostgreSQLOptions: models.PostgreSQLOptions{
					SSLCa:                  "comprehensive-ca-cert",
					SSLCert:                "comprehensive-ssl-cert",
					SSLKey:                 "comprehensive-ssl-key",
					AutoDiscoveryLimit:     new(int32(150)),
					MaxExporterConnections: 8,
				},

				ValkeyOptions: models.ValkeyOptions{
					SSLCa:   "comprehensive-valkey-ca",
					SSLCert: "comprehensive-valkey-cert",
					SSLKey:  "comprehensive-valkey-key",
				},
			}

			// Set custom labels on expected agent
			err = expectedAgent.SetCustomLabels(customLabels)
			require.NoError(t, err)

			// Compare the structures
			assert.Equal(t, expectedAgent.Disabled, agent.Disabled)
			assert.Equal(t, expectedAgent.Username, agent.Username)
			assert.Equal(t, expectedAgent.Password, agent.Password)
			assert.Equal(t, expectedAgent.AgentPassword, agent.AgentPassword)
			assert.Equal(t, expectedAgent.LogLevel, agent.LogLevel)
			assert.Equal(t, expectedAgent.TLS, agent.TLS)
			assert.Equal(t, expectedAgent.TLSSkipVerify, agent.TLSSkipVerify)
			assert.Equal(t, expectedAgent.ListenPort, agent.ListenPort)

			// Compare options structures
			assert.Equal(t, expectedAgent.ExporterOptions, agent.ExporterOptions)
			assert.Equal(t, expectedAgent.QANOptions, agent.QANOptions)
			assert.Equal(t, expectedAgent.AWSOptions, agent.AWSOptions)
			assert.Equal(t, expectedAgent.AzureOptions, agent.AzureOptions)
			assert.Equal(t, expectedAgent.MongoDBOptions, agent.MongoDBOptions)
			assert.Equal(t, expectedAgent.MySQLOptions, agent.MySQLOptions)
			assert.Equal(t, expectedAgent.PostgreSQLOptions, agent.PostgreSQLOptions)
			assert.Equal(t, expectedAgent.ValkeyOptions, agent.ValkeyOptions)

			// Verify custom labels
			actualLabels, err := agent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, customLabels, actualLabels)

			// Verify persistence in database by comparing with fresh fetch
			persistedAgent, err := models.FindAgentByID(q, "A7")
			require.NoError(t, err)

			// Compare all the changed fields with persisted agent
			assert.Equal(t, expectedAgent.Disabled, persistedAgent.Disabled)
			assert.Equal(t, expectedAgent.Username, persistedAgent.Username)
			assert.Equal(t, expectedAgent.Password, persistedAgent.Password)
			assert.Equal(t, expectedAgent.AgentPassword, persistedAgent.AgentPassword)
			assert.Equal(t, expectedAgent.LogLevel, persistedAgent.LogLevel)
			assert.Equal(t, expectedAgent.TLS, persistedAgent.TLS)
			assert.Equal(t, expectedAgent.TLSSkipVerify, persistedAgent.TLSSkipVerify)
			assert.Equal(t, expectedAgent.ListenPort, persistedAgent.ListenPort)

			// Compare persisted structures
			assert.Equal(t, expectedAgent.ExporterOptions, persistedAgent.ExporterOptions)
			assert.Equal(t, expectedAgent.QANOptions, persistedAgent.QANOptions)
			assert.Equal(t, expectedAgent.AWSOptions, persistedAgent.AWSOptions)
			assert.Equal(t, expectedAgent.AzureOptions, persistedAgent.AzureOptions)
			assert.Equal(t, expectedAgent.MongoDBOptions, persistedAgent.MongoDBOptions)
			assert.Equal(t, expectedAgent.MySQLOptions, persistedAgent.MySQLOptions)
			assert.Equal(t, expectedAgent.PostgreSQLOptions, persistedAgent.PostgreSQLOptions)
			assert.Equal(t, expectedAgent.ValkeyOptions, persistedAgent.ValkeyOptions)

			// Verify persisted custom labels
			persistedLabels, err := persistedAgent.GetCustomLabels()
			require.NoError(t, err)
			assert.Equal(t, customLabels, persistedLabels)
		})
	})

	t.Run("UpdateAgent", func(t *testing.T) {
		t.Run("PersistsCredentialsEncrypted", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			agent, err := models.FindAgentByID(q, "A2")
			require.NoError(t, err)

			agent.Username = new(models.AgentUsername("user"))
			agent.Password = new(models.AgentPassword("secret"))

			err = models.UpdateAgent(q, agent)
			require.NoError(t, err)

			// Verify the decrypted view matches what we set.
			updated, err := models.FindAgentByID(q, "A2")
			require.NoError(t, err)
			assert.Equal(t, "user", updated.Username.Reveal())
			assert.Equal(t, "secret", updated.Password.Reveal())

			// Verify the raw values stored in the DB are encrypted envelopes, not plaintext.
			var storedUsername, storedPassword string
			err = q.QueryRow("SELECT username, password FROM agents WHERE agent_id = $1", "A2").Scan(&storedUsername, &storedPassword)
			require.NoError(t, err)
			assert.True(t, encryption.IsEncrypted(storedUsername))
			assert.True(t, encryption.IsEncrypted(storedPassword))
		})

		t.Run("PreservesNonSensitiveFields", func(t *testing.T) {
			q, teardown := setup(t)
			defer teardown(t)

			agent, err := models.FindAgentByID(q, "A3")
			require.NoError(t, err)

			agent.Status = "RUNNING"

			err = models.UpdateAgent(q, agent)
			require.NoError(t, err)

			updated, err := models.FindAgentByID(q, "A3")
			require.NoError(t, err)
			assert.Equal(t, "RUNNING", updated.Status)
			assert.Equal(t, models.NodeExporterType, updated.AgentType)
			assert.Equal(t, new("N1"), updated.NodeID)
		})
	})
}

func TestChangeAgentParamsAffectsConnection(t *testing.T) {
	for name, tc := range map[string]struct {
		params   models.ChangeAgentParams
		expected bool
	}{
		"empty":            {models.ChangeAgentParams{}, false},
		"username":         {models.ChangeAgentParams{Username: new("user")}, true},
		"password":         {models.ChangeAgentParams{Password: new("pass")}, true},
		"vault path":       {models.ChangeAgentParams{VaultPath: new("secret/data/pmm")}, true},
		"tls":              {models.ChangeAgentParams{TLS: new(true)}, true},
		"tls skip verify":  {models.ChangeAgentParams{TLSSkipVerify: new(false)}, true},
		"listen port":      {models.ChangeAgentParams{ListenPort: new(uint32(9104))}, true},
		"mysql tls ca":     {models.ChangeAgentParams{MySQLOptions: &models.ChangeMySQLOptions{TLSCa: new("ca")}}, true},
		"mysql tls cert":   {models.ChangeAgentParams{MySQLOptions: &models.ChangeMySQLOptions{TLSCert: new("cert")}}, true},
		"mysql tls key":    {models.ChangeAgentParams{MySQLOptions: &models.ChangeMySQLOptions{TLSKey: new("key")}}, true},
		"postgres ssl ca":  {models.ChangeAgentParams{PostgreSQLOptions: &models.ChangePostgreSQLOptions{SSLCa: new("ca")}}, true},
		"postgres ssl key": {models.ChangeAgentParams{PostgreSQLOptions: &models.ChangePostgreSQLOptions{SSLKey: new("key")}}, true},
		"mongodb cert key": {models.ChangeAgentParams{MongoDBOptions: &models.ChangeMongoDBOptions{TLSCertificateKey: new("key")}}, true},
		"mongodb auth mechanism": {
			models.ChangeAgentParams{MongoDBOptions: &models.ChangeMongoDBOptions{AuthenticationMechanism: new("SCRAM-SHA-256")}},
			true,
		},
		"mongodb auth database": {
			models.ChangeAgentParams{MongoDBOptions: &models.ChangeMongoDBOptions{AuthenticationDatabase: new("admin")}},
			true,
		},
		"valkey ssl cert": {models.ChangeAgentParams{ValkeyOptions: &models.ChangeValkeyOptions{SSLCert: new("cert")}}, true},
		"metrics scheme":  {models.ChangeAgentParams{ExporterOptions: &models.ChangeExporterOptions{MetricsScheme: new("https")}}, true},
		"metrics path":    {models.ChangeAgentParams{ExporterOptions: &models.ChangeExporterOptions{MetricsPath: new("/metrics")}}, true},

		"enabled":        {models.ChangeAgentParams{Enabled: new(false)}, false},
		"custom labels":  {models.ChangeAgentParams{CustomLabels: &map[string]string{"env": "test"}}, false},
		"log level":      {models.ChangeAgentParams{LogLevel: new("debug")}, false},
		"agent password": {models.ChangeAgentParams{AgentPassword: new("pass")}, false},
		"empty option structs": {
			models.ChangeAgentParams{
				MySQLOptions:      &models.ChangeMySQLOptions{},
				PostgreSQLOptions: &models.ChangePostgreSQLOptions{},
				MongoDBOptions:    &models.ChangeMongoDBOptions{},
				ValkeyOptions:     &models.ChangeValkeyOptions{},
				ExporterOptions:   &models.ChangeExporterOptions{},
			},
			false,
		},
		"push metrics": {models.ChangeAgentParams{ExporterOptions: &models.ChangeExporterOptions{PushMetrics: new(true)}}, false},
		"mysql table count limit": {
			models.ChangeAgentParams{MySQLOptions: &models.ChangeMySQLOptions{TableCountTablestatsGroupLimit: new(int32(1000))}},
			false,
		},
		"mongodb collectors": {
			models.ChangeAgentParams{MongoDBOptions: &models.ChangeMongoDBOptions{EnableAllCollectors: new(true)}},
			false,
		},
		"qan options": {models.ChangeAgentParams{QANOptions: &models.ChangeQANOptions{MaxQueryLength: new(int32(1024))}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.expected, tc.params.AffectsConnection())
		})
	}
}

func TestResetHANodeConnections(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	node, err := models.CreateNode(db.Querier, models.ContainerNodeType, &models.CreateNodeParams{NodeName: "pmm-pmm-ha-client-0"})
	require.NoError(t, err)

	newAgent := func(t *testing.T, connectionID *string) string {
		t.Helper()

		agent, err := models.CreatePMMAgent(db.Querier, node.NodeID, nil)
		require.NoError(t, err)
		agent.IsConnected = true
		agent.ConnectionID = connectionID
		require.NoError(t, db.Update(agent))

		return agent.AgentID
	}

	agents := map[string]bool{
		newAgent(t, new("pmm-ha-0/1")): false,
		newAgent(t, new("pmm-ha-1/1")): true,
		// A node ID which only starts with this one names another replica.
		newAgent(t, new("pmm-ha-01/1")): true,
		newAgent(t, nil):                true,
		// Written by an earlier version, without an owner.
		newAgent(t, new("7c0e5a4e-1b7e-4f0c-9d3a-2a6f7e0b9c11")): true,
	}

	reset, err := models.ResetHANodeConnections(db.Querier, "pmm-ha-0")
	require.NoError(t, err)
	assert.Equal(t, int64(1), reset)

	for agentID, connected := range agents {
		agent, err := models.FindAgentByID(db.Querier, agentID)
		require.NoError(t, err)
		assert.Equal(t, connected, agent.IsConnected, pointer.GetString(agent.ConnectionID))
	}
}
