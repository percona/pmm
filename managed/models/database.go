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

package models

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/AlekSi/pointer"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"go.yaml.in/yaml/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/utils/env"
)

const (
	// PMMServerPostgreSQLServiceName is a special Service Name representing PMM Server's PostgreSQL Service.
	PMMServerPostgreSQLServiceName = "pmm-server-postgresql"
	// - minPGVersion stands for minimal required PostgreSQL server version for PMM Server.
	// The embedded cluster moves to PostgreSQL 18, but the client stays compatible with older
	// servers, so the floor stays at 14: raising it would make PMM refuse to start against an
	// external PostgreSQL 14 that its owner has not been able to migrate yet.
	minPGVersion float64 = 14
	// DefaultPostgreSQLAddr represent default local PostgreSQL database server address.
	DefaultPostgreSQLAddr = "127.0.0.1:5432"
	// PMMServerPostgreSQLNodeName is a special Node Name representing PMM Server's External PostgreSQL Node.
	PMMServerPostgreSQLNodeName = "pmm-server-db"

	// DisableSSLMode represent disable PostgreSQL ssl mode.
	DisableSSLMode string = "disable"
	// RequireSSLMode represent require PostgreSQL ssl mode.
	RequireSSLMode string = "require"
	// VerifyCaSSLMode represent verify-ca PostgreSQL ssl mode.
	VerifyCaSSLMode string = "verify-ca"
	// VerifyFullSSLMode represent verify-full PostgreSQL ssl mode.
	VerifyFullSSLMode string = "verify-full"
	// DefaultSnoozeDuration represents duration for which an update is snoozed (default = 7 days).
	DefaultSnoozeDuration time.Duration = 7 * 24 * time.Hour
)

// databaseSchema maps schema version from schema_migrations table (id column) to a slice of DDL queries.
//
//nolint:lll
var databaseSchema = [][]string{
	1: {
		`CREATE TABLE schema_migrations (
			id INTEGER NOT NULL,
			PRIMARY KEY (id)
		)`,

		`CREATE TABLE nodes (
			-- common
			node_id VARCHAR NOT NULL,
			node_type VARCHAR NOT NULL CHECK (node_type <> ''),
			node_name VARCHAR NOT NULL CHECK (node_name <> ''),
			machine_id VARCHAR CHECK (machine_id <> ''),
			distro VARCHAR NOT NULL,
			node_model VARCHAR NOT NULL,
			az VARCHAR NOT NULL,
			custom_labels TEXT,
			address VARCHAR NOT NULL,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			-- Container
			container_id VARCHAR CHECK (container_id <> ''),
			container_name VARCHAR CHECK (container_name <> ''),

			-- RemoteAmazonRDS
			region VARCHAR CHECK (region <> ''),

			PRIMARY KEY (node_id),
			UNIQUE (node_name),
			UNIQUE (container_id),
			UNIQUE (address, region)
		)`,

		`CREATE TABLE services (
			-- common
			service_id VARCHAR NOT NULL,
			service_type VARCHAR NOT NULL CHECK (service_type <> ''),
			service_name VARCHAR NOT NULL CHECK (service_name <> ''),
			node_id VARCHAR NOT NULL CHECK (node_id <> ''),
			environment VARCHAR NOT NULL,
			cluster VARCHAR NOT NULL,
			replication_set VARCHAR NOT NULL,
			custom_labels TEXT,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			address VARCHAR(255) CHECK (address <> ''),
			port INTEGER,

			PRIMARY KEY (service_id),
			UNIQUE (service_name),
			FOREIGN KEY (node_id) REFERENCES nodes (node_id)
		)`,

		`CREATE TABLE agents (
			-- common
			agent_id VARCHAR NOT NULL,
			agent_type VARCHAR NOT NULL CHECK (agent_type <> ''),
			runs_on_node_id VARCHAR CHECK (runs_on_node_id <> ''),
			pmm_agent_id VARCHAR CHECK (pmm_agent_id <> ''),
			custom_labels TEXT,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			-- state
			disabled BOOLEAN NOT NULL,
			status VARCHAR NOT NULL,
			listen_port INTEGER,
			version VARCHAR CHECK (version <> ''),

			-- Credentials to access service
			username VARCHAR CHECK (username <> ''),
			password VARCHAR CHECK (password <> ''),
			metrics_url VARCHAR CHECK (metrics_url <> ''),

			PRIMARY KEY (agent_id),
			FOREIGN KEY (runs_on_node_id) REFERENCES nodes (node_id),
			FOREIGN KEY (pmm_agent_id) REFERENCES agents (agent_id),
			CONSTRAINT runs_on_node_id_xor_pmm_agent_id CHECK ((runs_on_node_id IS NULL) <> (pmm_agent_id IS NULL)),
			CONSTRAINT runs_on_node_id_only_for_pmm_agent CHECK ((runs_on_node_id IS NULL) <> (agent_type='` + string(PMMAgentType) + `'))
		)`,

		`CREATE TABLE agent_nodes (
			agent_id VARCHAR NOT NULL,
			node_id VARCHAR NOT NULL,
			created_at TIMESTAMP NOT NULL,

			FOREIGN KEY (agent_id) REFERENCES agents (agent_id),
			FOREIGN KEY (node_id) REFERENCES nodes (node_id),
			UNIQUE (agent_id, node_id)
		)`,

		`CREATE TABLE agent_services (
			agent_id VARCHAR NOT NULL,
			service_id VARCHAR NOT NULL,
			created_at TIMESTAMP NOT NULL,

			FOREIGN KEY (agent_id) REFERENCES agents (agent_id),
			FOREIGN KEY (service_id) REFERENCES services (service_id),
			UNIQUE (agent_id, service_id)
		)`,

		`CREATE TABLE action_results (
			id VARCHAR NOT NULL,
			pmm_agent_id VARCHAR CHECK (pmm_agent_id <> ''),
			done BOOLEAN NOT NULL,
			error VARCHAR NOT NULL,
			output TEXT NOT NULL,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
	},

	2: {
		`CREATE TABLE settings (
			settings JSONB
		)`,
		`INSERT INTO settings (settings) VALUES ('{}')`,
	},

	3: {
		`ALTER TABLE agents
			ADD COLUMN tls BOOLEAN NOT NULL DEFAULT false,
			ADD COLUMN tls_skip_verify BOOLEAN NOT NULL DEFAULT false`,

		`ALTER TABLE agents
			ALTER COLUMN tls DROP DEFAULT,
			ALTER COLUMN tls_skip_verify DROP DEFAULT`,
	},

	4: {
		`ALTER TABLE agents
			ADD COLUMN query_examples_disabled BOOLEAN NOT NULL DEFAULT FALSE,
			ADD COLUMN max_query_log_size INTEGER NOT NULL DEFAULT 0`,

		`ALTER TABLE agents
			ALTER COLUMN query_examples_disabled DROP DEFAULT,
			ALTER COLUMN max_query_log_size DROP DEFAULT`,
	},

	5: {
		// e'\n' to treat \n as a newline, not as two characters
		`UPDATE nodes SET machine_id = trim(e'\n' from machine_id) WHERE machine_id IS NOT NULL`,
	},

	6: {
		`ALTER TABLE agents
			ADD COLUMN table_count INTEGER`,
	},

	7: {
		`ALTER TABLE agents
			ADD COLUMN node_id VARCHAR CHECK (node_id <> ''),
			ADD COLUMN service_id VARCHAR CHECK (service_id <> '')`,
		`UPDATE agents SET node_id=agent_nodes.node_id
			FROM agent_nodes
			WHERE agent_nodes.agent_id = agents.agent_id`,
		`UPDATE agents SET service_id=agent_services.service_id
			FROM agent_services
			WHERE agent_services.agent_id = agents.agent_id`,

		`DROP TABLE agent_nodes, agent_services`,

		`ALTER TABLE agents
			ADD CONSTRAINT node_id_or_service_id_or_pmm_agent_id CHECK (
				(CASE WHEN node_id IS NULL THEN 0 ELSE 1 END) +
  				(CASE WHEN service_id IS NULL THEN 0 ELSE 1 END) +
  				(CASE WHEN pmm_agent_id IS NOT NULL THEN 0 ELSE 1 END) = 1),
			ADD FOREIGN KEY (service_id) REFERENCES services(service_id),
			ADD FOREIGN KEY (node_id) REFERENCES nodes(node_id)`,
	},

	8: {
		// default to 1000 for soft migration from 2.1
		`ALTER TABLE agents
			ADD COLUMN table_count_tablestats_group_limit INTEGER NOT NULL DEFAULT 1000`,

		`ALTER TABLE agents
			ALTER COLUMN table_count_tablestats_group_limit DROP DEFAULT`,
	},

	9: {
		`ALTER TABLE agents
			ADD COLUMN aws_access_key VARCHAR,
			ADD COLUMN aws_secret_key VARCHAR`,
	},

	10: {
		// update 5/5/60 to 5/10/60 for 2.4 only if defaults were not changed
		`UPDATE settings SET
			settings = settings || '{"metrics_resolutions":{"hr": 5000000000, "mr": 10000000000, "lr": 60000000000}}'
			WHERE settings->'metrics_resolutions'->>'hr' = '5000000000'
			AND settings->'metrics_resolutions'->>'mr' = '5000000000'
			AND settings->'metrics_resolutions'->>'lr' = '60000000000'`,
	},

	11: {
		`ALTER TABLE services
			ADD COLUMN socket VARCHAR CONSTRAINT address_socket_check CHECK (
				(address IS NOT NULL AND socket IS NULL) OR (address IS NULL AND socket IS NOT NULL)
			)`,

		`ALTER TABLE services
			ADD CONSTRAINT address_port_check CHECK (
				(address IS NULL AND port IS NULL) OR (address IS NOT NULL AND port IS NOT NULL)
			),
			ADD CONSTRAINT port_check CHECK (
				port IS NULL OR (port > 0 AND port < 65535)
			)`,
	},

	12: {
		`ALTER TABLE agents
			ADD COLUMN rds_basic_metrics_disabled BOOLEAN NOT NULL DEFAULT FALSE,
			ADD COLUMN rds_enhanced_metrics_disabled BOOLEAN NOT NULL DEFAULT FALSE`,

		`ALTER TABLE agents
			ALTER COLUMN rds_basic_metrics_disabled DROP DEFAULT,
			ALTER COLUMN rds_enhanced_metrics_disabled DROP DEFAULT`,
	},

	13: {
		`ALTER TABLE services
			DROP CONSTRAINT address_socket_check`,

		`ALTER TABLE services
			ADD CONSTRAINT address_socket_check CHECK (
				(address IS NOT NULL AND socket IS NULL) OR (address IS NULL AND socket IS NOT NULL) OR (address IS NULL AND socket IS NULL)
			)`,
	},

	14: {
		`ALTER TABLE agents
			DROP CONSTRAINT node_id_or_service_id_or_pmm_agent_id,
			DROP CONSTRAINT runs_on_node_id_only_for_pmm_agent,
			DROP CONSTRAINT agents_metrics_url_check`,
		`ALTER TABLE agents
			ADD CONSTRAINT node_id_or_service_id_for_non_pmm_agent CHECK (
				(node_id IS NULL) <> (service_id IS NULL) OR (agent_type = '` + string(PMMAgentType) + `')),
			ADD CONSTRAINT runs_on_node_id_only_for_pmm_agent_and_external
				CHECK ((runs_on_node_id IS NULL) <> (agent_type='` + string(PMMAgentType) + `' OR agent_type='` + string(ExternalExporterType) + `' ))`,
		`ALTER TABLE agents RENAME COLUMN metrics_url TO metrics_path`,
		`ALTER TABLE agents
			ADD CONSTRAINT agents_metrics_path_check CHECK (metrics_path <> '')`,
		`ALTER TABLE agents ADD COLUMN metrics_scheme VARCHAR`,
	},

	15: {
		// query action results are binary data
		`ALTER TABLE action_results
			DROP COLUMN output,
			ADD COLUMN output bytea`,
	},

	16: {
		`ALTER TABLE services
			DROP CONSTRAINT port_check`,

		`ALTER TABLE services
			ADD CONSTRAINT port_check CHECK (
				port IS NULL OR (port > 0 AND port < 65536)
			)`,
	},

	17: {
		`CREATE TABLE kubernetes_clusters (
			id VARCHAR NOT NULL,
			kubernetes_cluster_name VARCHAR NOT NULL CHECK (kubernetes_cluster_name <> ''),
			kube_config TEXT NOT NULL CHECK (kube_config <> ''),
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id),
			UNIQUE (kubernetes_cluster_name)
		)`,
	},

	18: {
		`ALTER TABLE services
			ADD COLUMN external_group VARCHAR NOT NULL DEFAULT ''`,

		`UPDATE services SET external_group = 'external' WHERE service_type = '` + string(ExternalServiceType) + `'`,

		`ALTER TABLE services
			ALTER COLUMN external_group DROP DEFAULT`,

		// Only service with type external can have non empty value of group.
		`ALTER TABLE services
			ADD CONSTRAINT services_external_group_check CHECK (
				(service_type <> '` + string(ExternalServiceType) + `' AND external_group = '')
				OR
				(service_type = '` + string(ExternalServiceType) + `' AND external_group <> '')
			)`,
	},

	19: {
		`ALTER TABLE agents
			ADD COLUMN push_metrics BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE agents
			ALTER COLUMN push_metrics DROP DEFAULT`,
	},

	20: {
		`ALTER TABLE agents DROP CONSTRAINT runs_on_node_id_only_for_pmm_agent_and_external`,
	},

	21: {
		`ALTER TABLE agents
			ADD CONSTRAINT runs_on_node_id_only_for_pmm_agent
            CHECK (((runs_on_node_id IS NULL) <> (agent_type='` + string(PMMAgentType) + `'))  OR (agent_type='` + string(ExternalExporterType) + `'))`,
	},

	22: {
		`CREATE TABLE ia_channels (
			id VARCHAR NOT NULL,
			summary VARCHAR NOT NULL,
			type VARCHAR NOT NULL,

			email_config JSONB,
			pagerduty_config JSONB,
			slack_config JSONB,
			webhook_config JSONB,

			disabled BOOLEAN NOT NULL,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
	},

	23: {
		`CREATE TABLE ia_templates (
			name VARCHAR NOT NULL,
			version INTEGER NOT NULL,
			summary VARCHAR NOT NULL,
			tiers JSONB NOT NULL,
			expr VARCHAR NOT NULL,
			params JSONB,
			"for" BIGINT,
			severity VARCHAR NOT NULL,
			labels TEXT,
			annotations TEXT,
			source VARCHAR NOT NULL,
			yaml TEXT NOT NULL,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (name)
		)`,
	},

	24: {
		`CREATE TABLE ia_rules (
			id VARCHAR NOT NULL,
			template_name VARCHAR NOT NULL,
			summary VARCHAR NOT NULL,
			disabled BOOLEAN NOT NULL,
			params JSONB,
			"for" BIGINT,
			severity VARCHAR NOT NULL,
			custom_labels TEXT,
			filters JSONB,
			channel_ids JSONB NOT NULL,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
	},
	25: {
		`ALTER TABLE agents ADD COLUMN mongo_db_tls_options JSONB`,
	},
	26: {
		`ALTER TABLE ia_rules ALTER COLUMN channel_ids DROP NOT NULL`,
	},
	27: {
		`CREATE TABLE backup_locations (
			id VARCHAR NOT NULL,
			name VARCHAR NOT NULL CHECK (name <> ''),
			description VARCHAR NOT NULL,
			type VARCHAR NOT NULL CHECK (type <> ''),
			s3_config JSONB,
			pmm_server_config JSONB,
			pmm_client_config JSONB,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id),
			UNIQUE (name)
		)`,
	},
	28: {
		`ALTER TABLE agents ADD COLUMN disabled_collectors VARCHAR[]`,
	},
	29: {
		`CREATE TABLE artifacts (
			id VARCHAR NOT NULL,
			name VARCHAR NOT NULL CHECK (name <> ''),
			vendor VARCHAR NOT NULL CHECK (vendor <> ''),
			location_id VARCHAR NOT NULL CHECK (location_id <> ''),
			service_id VARCHAR NOT NULL CHECK (service_id <> ''),
			data_model VARCHAR NOT NULL CHECK (data_model <> ''),
			status VARCHAR NOT NULL CHECK (status <> ''),
			created_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
	},
	30: {
		`CREATE TABLE job_results (
			id VARCHAR NOT NULL,
			pmm_agent_id VARCHAR CHECK (pmm_agent_id <> ''),
			type VARCHAR NOT NULL,
			done BOOLEAN NOT NULL,
			error VARCHAR NOT NULL,
			result JSONB,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
	},
	31: {
		`ALTER TABLE agents
			ADD COLUMN azure_options VARCHAR`,
	},
	32: {
		`CREATE TABLE check_settings (
			name VARCHAR NOT NULL,
			interval VARCHAR NOT NULL,
			PRIMARY KEY (name)
		)`,
	},
	33: {
		`ALTER TABLE kubernetes_clusters ADD COLUMN pxc JSONB`,
		`ALTER TABLE kubernetes_clusters ADD COLUMN proxysql JSONB`,
		`ALTER TABLE kubernetes_clusters ADD COLUMN mongod JSONB`,
	},
	34: {
		`ALTER TABLE kubernetes_clusters ADD COLUMN haproxy JSONB`,
	},
	35: {
		`CREATE TABLE restore_history (
			id VARCHAR NOT NULL,
			artifact_id VARCHAR NOT NULL CHECK (artifact_id <> ''),
			service_id VARCHAR NOT NULL CHECK (service_id <> ''),
			status VARCHAR NOT NULL CHECK (status <> ''),
			started_at TIMESTAMP NOT NULL,
			finished_at TIMESTAMP,

			PRIMARY KEY (id),
			FOREIGN KEY (artifact_id) REFERENCES artifacts (id),
			FOREIGN KEY (service_id) REFERENCES services (service_id)
		)`,
	},
	36: {
		`ALTER TABLE agents
		ADD COLUMN mysql_options VARCHAR`,
	},
	37: {
		`ALTER TABLE agents ALTER COLUMN max_query_log_size TYPE BIGINT`,
	},
	38: {
		`DELETE FROM artifacts a
			WHERE NOT EXISTS (
				SELECT FROM backup_locations
   				WHERE id = a.location_id
   			)`,
		`ALTER TABLE artifacts ADD FOREIGN KEY (location_id) REFERENCES backup_locations (id)`,
		`ALTER TABLE artifacts DROP CONSTRAINT artifacts_service_id_check`,
	},
	39: {
		`CREATE TABLE scheduled_tasks (
			id VARCHAR NOT NULL,
			cron_expression VARCHAR NOT NULL CHECK (cron_expression <> ''),
			type VARCHAR NOT NULL CHECK (type <> ''),
			start_at TIMESTAMP,
			last_run TIMESTAMP,
			next_run TIMESTAMP,
			data JSONB,
			disabled BOOLEAN,
			running BOOLEAN,
			error VARCHAR,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
	},
	40: {
		`ALTER TABLE artifacts
      ADD COLUMN type VARCHAR NOT NULL CHECK (type <> '') DEFAULT 'on_demand',
      ADD COLUMN schedule_id VARCHAR`,
		`ALTER TABLE artifacts ALTER COLUMN type DROP DEFAULT`,
	},
	41: {
		`ALTER TABLE agents ADD COLUMN postgresql_options JSONB`,
	},
	42: {
		`ALTER TABLE agents
		ADD COLUMN agent_password VARCHAR CHECK (agent_password <> '')`,
	},
	43: {
		`UPDATE artifacts SET schedule_id = '' WHERE schedule_id IS NULL`,
		`ALTER TABLE artifacts ALTER COLUMN schedule_id SET NOT NULL`,
	},
	44: {
		`CREATE TABLE service_software_versions (
			service_id VARCHAR NOT NULL CHECK (service_id <> ''),
			service_type VARCHAR NOT NULL CHECK (service_type <> ''),
			software_versions JSONB,
			next_check_at TIMESTAMP,

			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (service_id),
			FOREIGN KEY (service_id) REFERENCES services (service_id) ON DELETE CASCADE
		);`,
		`INSERT INTO service_software_versions(
			service_id,
			service_type,
			software_versions,
			next_check_at,
			created_at,
			updated_at
		)
		SELECT
			service_id,
			service_type,
			'[]' AS software_versions,
			(NOW() AT TIME ZONE 'utc') AS next_check_at,
			(NOW() AT TIME ZONE 'utc') AS created_at,
			(NOW() AT TIME ZONE 'utc') AS updated_at
		FROM services
        WHERE service_type = 'mysql';`,
	},
	45: {
		`ALTER TABLE artifacts
			ADD COLUMN updated_at TIMESTAMP`,
		`UPDATE artifacts SET updated_at = created_at`,
		`ALTER TABLE artifacts ALTER COLUMN updated_at SET NOT NULL`,
		`ALTER TABLE job_results RENAME TO jobs`,
		`ALTER TABLE jobs
			ADD COLUMN data JSONB,
			ADD COLUMN retries INTEGER,
			ADD COLUMN interval BIGINT,
			ADD COLUMN timeout BIGINT
		`,
	},
	46: {
		`ALTER TABLE artifacts ADD COLUMN db_version VARCHAR NOT NULL DEFAULT ''`,
		`ALTER TABLE artifacts ALTER COLUMN db_version DROP DEFAULT`,
	},
	47: {
		`CREATE TABLE job_logs (
			job_id VARCHAR NOT NULL,
			chunk_id INTEGER NOT NULL,
			data TEXT NOT NULL,
			last_chunk BOOLEAN NOT NULL,
			FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE CASCADE,
			PRIMARY KEY (job_id, chunk_id)
		)`,
	},
	48: {
		`ALTER TABLE artifacts
      ADD COLUMN mode VARCHAR NOT NULL CHECK (mode <> '') DEFAULT 'snapshot'`,
		`ALTER TABLE artifacts ALTER COLUMN mode DROP DEFAULT`,
		`UPDATE scheduled_tasks set data = jsonb_set(data::jsonb, '{mysql_backup, data_model}', '"physical"') WHERE type = 'mysql_backup'`,
		`UPDATE scheduled_tasks set data = jsonb_set(data::jsonb, '{mysql_backup, mode}', '"snapshot"') WHERE type = 'mysql_backup'`,
		`UPDATE scheduled_tasks set data = jsonb_set(data::jsonb, '{mongodb_backup, data_model}', '"logical"') WHERE type = 'mongodb_backup'`,
		`UPDATE scheduled_tasks set data = jsonb_set(data::jsonb, '{mongodb_backup, mode}', '"snapshot"') WHERE type = 'mongodb_backup'`,
		`UPDATE jobs SET data = jsonb_set(data::jsonb, '{mongo_db_backup, mode}', '"snapshot"') WHERE type = 'mongodb_backup'`,
		`UPDATE jobs SET data = data - 'mongo_db_backup' || jsonb_build_object('mongodb_backup', data->'mongo_db_backup') WHERE type = 'mongodb_backup';`,
		`UPDATE jobs SET data = data - 'mongo_db_restore_backup' || jsonb_build_object('mongodb_restore_backup', data->'mongo_db_restore_backup') WHERE type = 'mongodb_restore_backup';`,
	},
	49: {
		`CREATE TABLE percona_sso_details (
			client_id VARCHAR NOT NULL,
			client_secret VARCHAR NOT NULL,
			issuer_url VARCHAR NOT NULL,
			scope VARCHAR NOT NULL,
			created_at TIMESTAMP NOT NULL
		)`,
	},
	50: {
		`INSERT INTO job_logs(
			job_id,
			chunk_id,
			data,
			last_chunk
		)
        SELECT
            id AS job_id,
            0 AS chunk_id,
            '' AS data,
            TRUE AS last_chunk
        FROM jobs j
			WHERE type = 'mongodb_backup' AND NOT EXISTS (
				SELECT FROM job_logs
				WHERE job_id = j.id
			);`,
	},
	51: {
		`ALTER TABLE services
			ADD COLUMN database_name VARCHAR NOT NULL DEFAULT ''`,
	},
	52: {
		`UPDATE services SET database_name = 'postgresql'
			WHERE service_type = 'postgresql' and database_name = ''`,
	},
	53: {
		`UPDATE services SET database_name = 'postgres'
			WHERE service_type = 'postgresql' and database_name = 'postgresql'`,
	},
	54: {
		`ALTER TABLE percona_sso_details
			ADD COLUMN access_token VARCHAR`,
	},
	55: {
		`DELETE FROM ia_rules`,
		`ALTER TABLE ia_rules
			RENAME COLUMN params TO params_values`,
		`ALTER TABLE ia_rules
			ADD COLUMN name VARCHAR NOT NULL,
			ADD COLUMN expr_template VARCHAR NOT NULL,
			ADD COLUMN params_definitions JSONB,
			ADD COLUMN default_for BIGINT,
			ADD COLUMN default_severity VARCHAR NOT NULL,
			ADD COLUMN labels TEXT,
			ADD COLUMN annotations TEXT`,
	},
	56: {
		`ALTER TABLE ia_templates
			DROP COLUMN tiers`,
	},
	57: {
		`ALTER TABLE percona_sso_details
			ADD COLUMN organization_id VARCHAR`,
	},
	58: {
		`UPDATE agents SET mongo_db_tls_options = jsonb_set(mongo_db_tls_options, '{stats_collections}', to_jsonb(string_to_array(mongo_db_tls_options->>'stats_collections', ',')))
			WHERE 'mongo_db_tls_options' is not null AND jsonb_typeof(mongo_db_tls_options->'stats_collections') = 'string'`,
	},
	59: {
		`DELETE FROM percona_sso_details WHERE organization_id IS NULL`,
	},
	60: {
		`ALTER TABLE percona_sso_details
			RENAME COLUMN client_id TO pmm_managed_client_id;
		ALTER TABLE percona_sso_details
			RENAME COLUMN client_secret TO pmm_managed_client_secret;
		ALTER TABLE percona_sso_details
			ADD COLUMN grafana_client_id VARCHAR NOT NULL,
			ADD COLUMN pmm_server_name VARCHAR NOT NULL,
			ALTER COLUMN organization_id SET NOT NULL`,
	},
	61: {
		`UPDATE settings SET settings = settings #- '{sass, stt_enabled}';`,
	},
	62: {
		`ALTER TABLE agents
		ADD COLUMN process_exec_path TEXT`,
	},
	63: {
		`ALTER TABLE agents
			ADD COLUMN log_level VARCHAR`,
	},
	64: {
		`UPDATE artifacts SET data_model = 'logical'`,
	},
	65: {
		`CREATE TABLE user_flags (
			id INTEGER NOT NULL,
			tour_done BOOLEAN NOT NULL DEFAULT false,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
	},
	66: {
		`UPDATE settings SET settings = settings #- '{ia, enabled}';`,
		`UPDATE settings SET settings = settings - 'ia' || jsonb_build_object('alerting', settings->'ia');`,
		`UPDATE ia_rules SET disabled = TRUE`,
	},
	67: {
		`UPDATE agents
		SET log_level = 'error'
		WHERE log_level = 'fatal'
		AND agent_type IN (
			'node_exporter',
			'mysqld_exporter',
			'postgres_exporter'
		);`,
	},
	68: {
		`ALTER TABLE agents
			ADD COLUMN max_query_length INTEGER NOT NULL DEFAULT 0`,

		`ALTER TABLE agents
			ALTER COLUMN max_query_length DROP DEFAULT`,
	},
	69: {
		`ALTER TABLE backup_locations
			DROP COLUMN pmm_server_config`,
	},
	70: {
		`ALTER TABLE restore_history
			ADD COLUMN pitr_timestamp TIMESTAMP`,
	},
	71: {
		`ALTER TABLE backup_locations
			RENAME COLUMN pmm_client_config TO filesystem_config`,
	},
	72: {
		`ALTER TABLE user_flags
			ADD COLUMN alerting_tour_done BOOLEAN NOT NULL DEFAULT false`,
	},
	73: {
		`CREATE TABLE roles (
			id SERIAL PRIMARY KEY,
			title VARCHAR NOT NULL UNIQUE,
			filter TEXT NOT NULL,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);

		CREATE TABLE user_roles (
			user_id INTEGER NOT NULL,
			role_id INTEGER NOT NULL,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (user_id, role_id)
		);

		CREATE INDEX role_id_index ON user_roles (role_id);

		WITH rows AS (
			INSERT INTO roles
			(title, filter, created_at, updated_at)
			VALUES
			('Full access', '', NOW(), NOW())
			RETURNING id
		), settings_id AS (
			UPDATE settings SET settings['default_role_id'] = (SELECT to_jsonb(id) FROM rows)
		)

		INSERT INTO user_roles
		(user_id, role_id, created_at, updated_at)
		SELECT u.id, (SELECT id FROM rows), NOW(), NOW() FROM user_flags u;`,
	},
	74: {
		`UPDATE scheduled_tasks
			SET "data" = jsonb_set("data", array["type", 'name'], to_jsonb("data"->"type"->>'name' || '-pmm-renamed-' || gen_random_uuid()))
			WHERE "data"->"type"->>'name' IN (SELECT "data"->"type"->>'name' nm FROM scheduled_tasks GROUP BY nm HAVING COUNT(*) > 1);
		CREATE UNIQUE INDEX scheduled_tasks_data_name_idx ON scheduled_tasks(("data"->"type"->>'name'))`,
	},
	75: {
		`ALTER TABLE kubernetes_clusters
            ADD COLUMN ready BOOLEAN NOT NULL DEFAULT false`,
	},
	76: {
		`ALTER TABLE roles
		ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
	},
	77: {
		`UPDATE scheduled_tasks
			SET data = jsonb_set(data, '{mongodb_backup, cluster_name}', to_jsonb((SELECT cluster FROM services WHERE services.service_id = data->'mongodb_backup'->>'service_id')))
			WHERE type = 'mongodb_backup'`,
	},
	78: {
		`INSERT INTO service_software_versions(
			service_id,
			service_type,
			software_versions,
			next_check_at,
			created_at,
			updated_at
		)
		SELECT
			service_id,
			service_type,
			'[]' AS software_versions,
			(NOW() AT TIME ZONE 'utc') AS next_check_at,
			(NOW() AT TIME ZONE 'utc') AS created_at,
			(NOW() AT TIME ZONE 'utc') AS updated_at
		FROM services
        WHERE service_type = 'mongodb';`,
	},
	79: {
		`CREATE TABLE onboarding_system_tips (
			 id INTEGER PRIMARY KEY,
			 is_completed BOOLEAN NOT NULL,

			 created_at TIMESTAMP NOT NULL,
			 updated_at TIMESTAMP NOT NULL
		);

		INSERT INTO onboarding_system_tips(
			id, is_completed, created_at, updated_at
		) VALUES
			(1, false, current_timestamp, current_timestamp),
			(2, false, current_timestamp, current_timestamp),
			(3, false, current_timestamp, current_timestamp);

		CREATE TABLE onboarding_user_tips (
		   id SERIAL PRIMARY KEY,
		   tip_id INTEGER NOT NULL,
		   user_id INTEGER NOT NULL,
		   is_completed BOOLEAN NOT NULL,

		   created_at TIMESTAMP NOT NULL,
		   updated_at TIMESTAMP NOT NULL,
		   UNIQUE (user_id, tip_id)
		);
		`,
	},
	80: {
		`ALTER TABLE kubernetes_clusters ADD COLUMN postgresql JSONB`,
		`ALTER TABLE kubernetes_clusters ADD COLUMN pgbouncer JSONB`,
		`ALTER TABLE kubernetes_clusters ADD COLUMN pgbackrest JSONB`,
	},
	81: {
		`ALTER TABLE artifacts
		ADD COLUMN is_sharded_cluster BOOLEAN NOT NULL DEFAULT FALSE`,
	},
	82: {
		`ALTER TABLE artifacts
    		ADD COLUMN folder VARCHAR NOT NULL DEFAULT '',
			ADD COLUMN metadata_list JSONB;

		UPDATE scheduled_tasks
		SET data = jsonb_set(data, '{mongodb_backup, folder}', data->'mongodb_backup'->'name')
		WHERE type = 'mongodb_backup';`,
	},
	83: {
		`DROP TABLE IF EXISTS onboarding_system_tips`,
		`DROP TABLE IF EXISTS onboarding_user_tips`,
	},
	84: {
		`ALTER TABLE agents
		ADD COLUMN comments_parsing_disabled BOOLEAN NOT NULL DEFAULT TRUE`,

		`ALTER TABLE agents
		ALTER COLUMN comments_parsing_disabled DROP DEFAULT`,
	},
	85: {
		`ALTER TABLE services ADD COLUMN version VARCHAR`,
	},
	86: {
		`ALTER TABLE agents
		ADD COLUMN expose_exporter BOOLEAN NOT NULL DEFAULT TRUE;`,

		`ALTER TABLE agents
		ALTER COLUMN expose_exporter DROP DEFAULT`,
	},
	87: {
		`CREATE TABLE dumps (
			id VARCHAR NOT NULL,
			status VARCHAR NOT NULL CHECK (status <> ''),
			service_names VARCHAR[],
			start_time TIMESTAMP,
			end_time TIMESTAMP,
			export_qan BOOLEAN NOT NULL,
			ignore_load BOOLEAN NOT NULL,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
			)`,

		`CREATE TABLE dump_logs (
			dump_id VARCHAR NOT NULL,
			chunk_id INTEGER NOT NULL,
			data TEXT NOT NULL,
			last_chunk BOOLEAN NOT NULL,
			FOREIGN KEY (dump_id) REFERENCES dumps (id) ON DELETE CASCADE,
			PRIMARY KEY (dump_id, chunk_id)
		)`,
	},
	88: {
		`ALTER TABLE agents ADD COLUMN metrics_resolutions JSONB`,
	},
	100: {
		`DROP TABLE kubernetes_clusters`,
	},
	101: {
		`DROP TABLE IF EXISTS ia_channels`,
		`DROP TABLE IF EXISTS ia_rules`,
		`ALTER TABLE ia_templates RENAME TO alert_rule_templates`,
		`UPDATE settings SET settings = settings #- '{alerting, email_settings}';`,
		`UPDATE settings SET settings = settings #- '{alerting, slack_settings}';`,
	},
	102: {
		`UPDATE settings SET settings = settings - 'alert_manager_url'`,
	},
	103: {
		`UPDATE settings SET settings = jsonb_insert(settings, '{alerting,enabled}', to_jsonb(NOT ((settings#>'{alerting,disabled}')::boolean))) WHERE (settings#>'{alerting,disabled}') IS NOT NULL`,
		`UPDATE settings SET settings = settings #- '{alerting, disabled}';`,

		`UPDATE settings SET settings = settings || jsonb_set(settings, '{updates,enabled}', to_jsonb( NOT ((settings#>'{updates,disabled}')::boolean))) WHERE (settings#>'{updates,disabled}') IS NOT NULL`,
		`UPDATE settings SET settings = settings #- '{updates, disabled}';`,

		`UPDATE settings SET settings = settings || jsonb_set(settings, '{telemetry,enabled}', to_jsonb( NOT ((settings#>'{telemetry,disabled}')::boolean))) WHERE (settings#>'{telemetry,disabled}') IS NOT NULL`,
		`UPDATE settings SET settings = settings #- '{telemetry, disabled}';`,

		`UPDATE settings SET settings = settings || jsonb_set(settings, '{backup_management,enabled}', to_jsonb( NOT ((settings#>'{backup_management,disabled}')::boolean))) WHERE (settings#>'{backup_management,disabled}') IS NOT NULL`,
		`UPDATE settings SET settings = settings #- '{backup_management, disabled}';`,

		`UPDATE settings SET settings = settings || jsonb_set(settings, '{sass,enabled}', to_jsonb( NOT ((settings#>'{sass,stt_disabled}')::boolean))) WHERE (settings#>'{sass,stt_disabled}') IS NOT NULL`,
		`UPDATE settings SET settings = settings #- '{sass, stt_disabled}';`,
	},
	104: {
		`UPDATE settings SET settings = settings || jsonb_set(settings, '{sass,disabled_advisors}', settings#>'{sass,disabled_stt_checks}') WHERE (settings#>'{sass,disabled_stt_checks}') IS NOT NULL`,
		`UPDATE settings SET settings = settings #- '{sass,disabled_stt_checks}';`,

		`UPDATE settings SET settings = settings || jsonb_set(settings, '{sass,advisor_run_intervals}', settings#>'{sass,stt_check_intervals}') WHERE (settings#>'{sass,disabled_stt_checks}') IS NOT NULL`,
		`UPDATE settings SET settings = settings #- '{sass,stt_check_intervals}';`,
	},
	105: {
		`ALTER TABLE agents DROP CONSTRAINT agents_node_id_fkey;`,
		`ALTER TABLE agents DROP CONSTRAINT agents_pmm_agent_id_fkey;`,
		`ALTER TABLE agents DROP CONSTRAINT agents_runs_on_node_id_fkey;`,
		`ALTER TABLE agents DROP CONSTRAINT agents_service_id_fkey;`,
		`ALTER TABLE artifacts DROP CONSTRAINT artifacts_location_id_fkey;`,
		`ALTER TABLE dump_logs DROP CONSTRAINT dump_logs_dump_id_fkey;`,
		`ALTER TABLE job_logs DROP CONSTRAINT job_logs_job_id_fkey;`,
		`ALTER TABLE restore_history DROP CONSTRAINT restore_history_artifact_id_fkey;`,
		`ALTER TABLE restore_history DROP CONSTRAINT restore_history_service_id_fkey;`,
		`ALTER TABLE service_software_versions DROP CONSTRAINT service_software_versions_service_id_fkey;`,
		`ALTER TABLE services DROP CONSTRAINT services_node_id_fkey;`,

		`UPDATE action_results SET id = SUBSTRING(id, 12) WHERE id LIKE '/action_id/%';`,
		`UPDATE action_results SET pmm_agent_id = SUBSTRING(pmm_agent_id, 11) WHERE pmm_agent_id LIKE '/agent_id/%';`,

		`UPDATE agents SET agent_id = SUBSTRING(agent_id, 11) WHERE agent_id LIKE '/agent_id/%';`,
		`UPDATE agents SET pmm_agent_id = SUBSTRING(pmm_agent_id, 11) WHERE pmm_agent_id LIKE '/agent_id/%';`,
		`UPDATE agents SET runs_on_node_id = SUBSTRING(runs_on_node_id, 10) WHERE runs_on_node_id LIKE '/node_id/%';`,
		`UPDATE agents SET node_id = SUBSTRING(node_id, 10) WHERE node_id LIKE '/node_id/%';`,
		`UPDATE agents SET service_id = SUBSTRING(service_id, 13) WHERE service_id LIKE '/service_id/%';`,

		`UPDATE artifacts SET id = SUBSTRING(id, 14) WHERE id LIKE '/artifact_id/%';`,
		`UPDATE artifacts SET location_id = SUBSTRING(location_id, 14) WHERE location_id LIKE '/location_id/%';`,
		`UPDATE artifacts SET service_id = SUBSTRING(service_id, 13) WHERE service_id LIKE '/service_id/%';`,
		`UPDATE artifacts SET schedule_id = SUBSTRING(schedule_id, 20) WHERE schedule_id LIKE '/scheduled_task_id/%';`,

		`UPDATE backup_locations SET id = SUBSTRING(id, 14) WHERE id LIKE '/location_id/%';`,

		`UPDATE job_logs SET job_id = SUBSTRING(job_id, 9) WHERE job_id LIKE '/job_id/%';`,

		`UPDATE jobs SET id = SUBSTRING(id, 9) WHERE id LIKE '/job_id/%';`,
		`UPDATE jobs SET pmm_agent_id = SUBSTRING(pmm_agent_id, 11) WHERE pmm_agent_id LIKE '/agent_id/%';`,

		`UPDATE nodes SET node_id = SUBSTRING(node_id, 10) WHERE node_id LIKE '/node_id/%';`,
		`UPDATE nodes SET machine_id = SUBSTRING(machine_id, 13) WHERE machine_id LIKE '/machine_id/%';`,

		`UPDATE restore_history SET id = SUBSTRING(id, 13) WHERE id LIKE '/restore_id/%';`,
		`UPDATE restore_history SET artifact_id = SUBSTRING(artifact_id, 14) WHERE artifact_id LIKE '/artifact_id/%';`,
		`UPDATE restore_history SET service_id = SUBSTRING(service_id, 13) WHERE service_id LIKE '/service_id/%';`,

		`UPDATE scheduled_tasks SET id = SUBSTRING(id, 20) WHERE id LIKE '/scheduled_task_id/%';`,

		`UPDATE service_software_versions SET service_id = SUBSTRING(service_id, 13) WHERE service_id LIKE '/service_id/%';`,

		`UPDATE services SET service_id = SUBSTRING(service_id, 13) WHERE service_id LIKE '/service_id/%';`,
		`UPDATE services SET node_id = SUBSTRING(node_id, 10) WHERE node_id LIKE '/node_id/%';`,

		`ALTER TABLE agents ADD CONSTRAINT agents_node_id_fkey FOREIGN KEY (node_id) REFERENCES nodes (node_id);`,
		`ALTER TABLE agents ADD CONSTRAINT agents_pmm_agent_id_fkey FOREIGN KEY (pmm_agent_id) REFERENCES agents (agent_id);`,
		`ALTER TABLE agents ADD CONSTRAINT agents_runs_on_node_id_fkey FOREIGN KEY (runs_on_node_id) REFERENCES nodes (node_id);`,
		`ALTER TABLE agents ADD CONSTRAINT agents_service_id_fkey FOREIGN KEY (service_id) REFERENCES services (service_id);`,
		`ALTER TABLE artifacts ADD CONSTRAINT artifacts_location_id_fkey FOREIGN KEY (location_id) REFERENCES backup_locations (id);`,
		`ALTER TABLE dump_logs ADD CONSTRAINT dump_logs_dump_id_fkey FOREIGN KEY (dump_id) REFERENCES dumps (id) ON DELETE CASCADE;`,
		`ALTER TABLE job_logs ADD CONSTRAINT job_logs_job_id_fkey FOREIGN KEY (job_id) REFERENCES jobs (id) ON DELETE CASCADE;`,
		`ALTER TABLE restore_history ADD CONSTRAINT restore_history_artifact_id_fkey FOREIGN KEY (artifact_id) REFERENCES artifacts (id);`,
		`ALTER TABLE restore_history ADD CONSTRAINT restore_history_service_id_fkey FOREIGN KEY (service_id) REFERENCES services (service_id);`,
		`ALTER TABLE service_software_versions ADD CONSTRAINT service_software_versions_service_id_fkey FOREIGN KEY (service_id) REFERENCES services (service_id) ON DELETE CASCADE;`,
		`ALTER TABLE services ADD CONSTRAINT services_node_id_fkey FOREIGN KEY (node_id) REFERENCES nodes (node_id);`,
	},
	106: {
		`ALTER TABLE user_flags
			ADD COLUMN snoozed_pmm_version VARCHAR NOT NULL DEFAULT ''`,
	},
	107: {
		`ALTER TABLE agents ADD COLUMN exporter_options JSONB`,
		`UPDATE agents SET exporter_options = '{}'::jsonb`,
		`ALTER TABLE agents ADD COLUMN qan_options JSONB`,
		`UPDATE agents SET qan_options = '{}'::jsonb`,
		`ALTER TABLE agents ADD COLUMN aws_options JSONB`,
		`UPDATE agents SET aws_options = '{}'::jsonb`,

		`ALTER TABLE agents ALTER COLUMN azure_options TYPE JSONB USING to_jsonb(azure_options)`,
		`UPDATE agents SET azure_options = '{}'::jsonb WHERE azure_options IS NULL`,
		`ALTER TABLE agents ALTER COLUMN mysql_options TYPE JSONB USING to_jsonb(mysql_options)`,
		`UPDATE agents SET mysql_options = '{}'::jsonb WHERE mysql_options IS NULL`,

		`ALTER TABLE agents RENAME COLUMN mongo_db_tls_options TO mongo_options`,
		`UPDATE agents SET mongo_options = '{}'::jsonb WHERE mongo_options IS NULL`,

		`UPDATE agents SET postgresql_options = '{}'::jsonb WHERE postgresql_options IS NULL`,

		`UPDATE agents SET exporter_options['expose_exporter'] = to_jsonb(expose_exporter)`,
		`UPDATE agents SET exporter_options['push_metrics'] = to_jsonb(push_metrics)`,
		`UPDATE agents SET exporter_options['disabled_collectors'] = to_jsonb(disabled_collectors)`,
		`UPDATE agents SET exporter_options['metrics_resolutions'] = to_jsonb(metrics_resolutions)`,
		`UPDATE agents SET exporter_options['metrics_path'] = to_jsonb(metrics_path)`,
		`UPDATE agents SET exporter_options['metrics_scheme'] = to_jsonb(metrics_scheme)`,

		`ALTER TABLE agents DROP COLUMN expose_exporter`,
		`ALTER TABLE agents DROP COLUMN push_metrics`,
		`ALTER TABLE agents DROP COLUMN disabled_collectors`,
		`ALTER TABLE agents DROP COLUMN metrics_resolutions`,
		`ALTER TABLE agents DROP COLUMN metrics_path`,
		`ALTER TABLE agents DROP COLUMN metrics_scheme`,

		`UPDATE agents SET qan_options['max_query_length'] = to_jsonb(max_query_length)`,
		`UPDATE agents SET qan_options['max_query_log_size'] = to_jsonb(max_query_log_size)`,
		`UPDATE agents SET qan_options['query_examples_disabled'] = to_jsonb(query_examples_disabled)`,
		`UPDATE agents SET qan_options['comments_parsing_disabled'] = to_jsonb(comments_parsing_disabled)`,
		`ALTER TABLE agents DROP COLUMN max_query_length`,
		`ALTER TABLE agents DROP COLUMN max_query_log_size`,
		`ALTER TABLE agents DROP COLUMN query_examples_disabled`,
		`ALTER TABLE agents DROP COLUMN comments_parsing_disabled`,

		`UPDATE agents SET aws_options['aws_access_key'] = to_jsonb(aws_access_key);`,
		`UPDATE agents SET aws_options['aws_secret_key'] = to_jsonb(aws_secret_key);`,
		`UPDATE agents SET aws_options['rds_basic_metrics_disabled'] = to_jsonb(rds_basic_metrics_disabled);`,
		`UPDATE agents SET aws_options['rds_enhanced_metrics_disabled'] = to_jsonb(rds_enhanced_metrics_disabled);`,
		`ALTER TABLE agents DROP COLUMN aws_access_key`,
		`ALTER TABLE agents DROP COLUMN aws_secret_key`,
		`ALTER TABLE agents DROP COLUMN rds_basic_metrics_disabled`,
		`ALTER TABLE agents DROP COLUMN rds_enhanced_metrics_disabled`,

		`UPDATE agents SET mysql_options['table_count'] = to_jsonb(table_count);`,
		`UPDATE agents SET mysql_options['table_count_tablestats_group_limit'] = to_jsonb(table_count_tablestats_group_limit);`,
		`ALTER TABLE agents DROP COLUMN table_count`,
		`ALTER TABLE agents DROP COLUMN table_count_tablestats_group_limit`,
	},
	108: {
		`ALTER TABLE user_flags
			ADD COLUMN snoozed_api_keys_migration BOOLEAN NOT NULL DEFAULT false`,
	},
	109: {
		`ALTER TABLE user_flags DROP COLUMN snoozed_api_keys_migration`,
	},
	110: {
		`ALTER TABLE nodes ADD COLUMN instance_id VARCHAR NOT NULL DEFAULT ''`,
		`UPDATE nodes SET instance_id = address WHERE instance_id = ''`,
	},
	111: {
		`ALTER TABLE agents ADD COLUMN valkey_options JSONB`,
		`UPDATE agents SET valkey_options = '{}'::jsonb`,
	},
	112: {
		`UPDATE agents SET disabled = true WHERE agent_type = 'qan-postgresql-pgstatements-agent' AND service_id = (SELECT service_id FROM services WHERE service_name = 'pmm-server-postgresql' LIMIT 1);`,
	},
	113: {
		// Reset product tour for new navigation
		`UPDATE user_flags SET tour_done = false;

		ALTER TABLE user_flags
			ADD COLUMN snoozed_at TIMESTAMP,
			ADD COLUMN snooze_count INTEGER NOT NULL DEFAULT 0;

		UPDATE settings
			SET settings = settings || '{"updates": {"snooze_duration": ` + strconv.FormatInt(DefaultSnoozeDuration.Nanoseconds(), 10) + `}}'
			WHERE settings->'updates' IS NULL
			OR settings->'updates'->'snooze_duration' IS NULL`,
	},
	114: {
		`ALTER TABLE agents ADD COLUMN environment_variables TEXT`,
	},
	115: {
		`ALTER TABLE agents ADD COLUMN is_connected BOOLEAN NOT NULL DEFAULT false`,
		`ALTER TABLE nodes ADD COLUMN is_pmm_server_node BOOLEAN NOT NULL DEFAULT false`,
	},
	116: {
		`ALTER TABLE agents ADD COLUMN rta_options JSONB`,
		`UPDATE agents SET rta_options = '{}'::jsonb`,
	},
	117: {
		`DROP TABLE IF EXISTS percona_sso_details`,
	},
	118: {
		`ALTER TABLE dumps ADD COLUMN encrypted boolean NOT NULL DEFAULT false`,
		`UPDATE dumps SET encrypted = false`,
	},
	119: {
		// Only mongodb_exporter reads environment variables; clear the unused copies on other agents.
		`UPDATE agents SET environment_variables = NULL
			WHERE environment_variables IS NOT NULL
			AND agent_type <> 'mongodb_exporter'`,
	},
	120: {
		// Lowercase RDS instance IDs, as AWS stores them and rds_exporter matches them exactly; fill missing
		// ones from a bare address, which is the instance identifier (endpoint addresses are left alone).
		`UPDATE nodes SET instance_id = lower(instance_id) WHERE node_type = 'remote_rds' AND instance_id <> lower(instance_id)`,
		`UPDATE nodes SET instance_id = lower(address) WHERE node_type = 'remote_rds' AND instance_id = '' AND address NOT LIKE '%.%'`,
	},
	121: {
		`CREATE TABLE alert_rules (
			rule_id VARCHAR NOT NULL CHECK (rule_id <> ''),
			params JSONB NOT NULL,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (rule_id)
		)`,

		// target is polymorphic - a node_id, a service_id, or a cluster label value -
		// so it carries no foreign key: cluster is a label value with no referent table.
		// Rows for a deleted node or service are removed by the removal API instead.
		`CREATE TABLE alert_rule_threshold_overrides (
			id VARCHAR NOT NULL,
			rule_id VARCHAR NOT NULL,
			param_name VARCHAR NOT NULL CHECK (param_name <> ''),
			scope VARCHAR NOT NULL CHECK (scope <> ''),
			target VARCHAR NOT NULL CHECK (target <> ''),
			-- NaN equals itself in PostgreSQL, so <> 'NaN' is the check that rejects it.
			value DOUBLE PRECISION NOT NULL
				CHECK (value <> 'NaN'::float8 AND value > '-Infinity'::float8 AND value < 'Infinity'::float8),
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id),
			UNIQUE (rule_id, param_name, scope, target),
			FOREIGN KEY (rule_id) REFERENCES alert_rules (rule_id) ON DELETE CASCADE
		)`,

		`CREATE INDEX alert_rule_threshold_overrides_target_idx
			ON alert_rule_threshold_overrides (scope, target)`,
	},
	122: {
		`CREATE TABLE om_topology_runs (
			run_id            VARCHAR PRIMARY KEY,
			started_at        TIMESTAMP NOT NULL,
			finished_at       TIMESTAMP,
			status            VARCHAR NOT NULL,
			services_total    INTEGER NOT NULL DEFAULT 0,
			services_resolved INTEGER NOT NULL DEFAULT 0,
			services_orphaned INTEGER NOT NULL DEFAULT 0,
			probes_ok         INTEGER NOT NULL DEFAULT 0,
			services_stale    INTEGER NOT NULL DEFAULT 0,
			origin_node       VARCHAR NOT NULL DEFAULT '',
			sources           JSONB,
			errors            JSONB,
			created_at        TIMESTAMP NOT NULL
		)`,
		`CREATE INDEX om_topology_runs_started_at_idx ON om_topology_runs (started_at DESC)`,

		`CREATE TABLE om_topology_snapshots (
			run_id         VARCHAR PRIMARY KEY REFERENCES om_topology_runs (run_id) ON DELETE CASCADE,
			generated_at   TIMESTAMP NOT NULL,
			observed_at    TIMESTAMP,
			stale          BOOLEAN NOT NULL DEFAULT false,
			schema_version INTEGER NOT NULL,
			document       JSONB NOT NULL,
			created_at     TIMESTAMP NOT NULL
		)`,
		`CREATE INDEX om_topology_snapshots_generated_at_idx ON om_topology_snapshots (generated_at DESC)`,
	},
	123: {
		`CREATE TABLE om_bootstrap_secrets (
			run_id           VARCHAR PRIMARY KEY,
			mongodb_username VARCHAR NOT NULL,
			mongodb_password VARCHAR NOT NULL,
			key_file         VARCHAR NOT NULL,
			created_at       TIMESTAMP NOT NULL
		)`,
	},
	124: {
		`CREATE TABLE om_bootstrap_run_configs (
			run_id        VARCHAR PRIMARY KEY,
			environment   VARCHAR NOT NULL,
			cluster       VARCHAR NOT NULL,
			created_at    TIMESTAMP NOT NULL,
			registered_at TIMESTAMP
		)`,
	},
	125: {
		`ALTER TABLE om_bootstrap_secrets ADD COLUMN admin_username VARCHAR NOT NULL DEFAULT ''`,
		`ALTER TABLE om_bootstrap_secrets ADD COLUMN admin_password VARCHAR NOT NULL DEFAULT ''`,
		`ALTER TABLE om_bootstrap_secrets ALTER COLUMN admin_username DROP DEFAULT, ALTER COLUMN admin_password DROP DEFAULT`,
	},
	126: {
		`CREATE TABLE advisor_insights (
			id VARCHAR NOT NULL,
			run_id VARCHAR NOT NULL,
			check_name VARCHAR NOT NULL CHECK (check_name <> ''),
			category VARCHAR NOT NULL,
			service_id VARCHAR NOT NULL,
			service_name VARCHAR NOT NULL,
			service_type VARCHAR NOT NULL,
			node_id VARCHAR NOT NULL,
			node_name VARCHAR NOT NULL,
			environment VARCHAR NOT NULL,
			cluster VARCHAR NOT NULL,
			replication_set VARCHAR NOT NULL,
			region VARCHAR NOT NULL,
			az VARCHAR NOT NULL,
			status VARCHAR NOT NULL CHECK (status <> ''),
			summary VARCHAR NOT NULL,
			description TEXT NOT NULL,
			outcome TEXT NOT NULL,
			read_more_url VARCHAR NOT NULL,
			severity VARCHAR,
			labels TEXT,
			checked_at TIMESTAMP,
			triggered_by VARCHAR NOT NULL,

			PRIMARY KEY (id)
		)`,
		`CREATE INDEX advisor_insights_run_id_idx ON advisor_insights (run_id)`,
		`CREATE INDEX advisor_insights_service_id_idx ON advisor_insights (service_id)`,
		`CREATE INDEX advisor_insights_checked_at_idx ON advisor_insights (checked_at)`,
	},
	127: {
		`CREATE TABLE advisor_checks (
			name VARCHAR(128) NOT NULL CHECK (name <> ''),
			source VARCHAR NOT NULL CHECK (source <> ''),
			version INTEGER NOT NULL,
			summary VARCHAR NOT NULL,
			description TEXT NOT NULL,
			category VARCHAR NOT NULL,
			technology VARCHAR NOT NULL,
			disabled BOOLEAN NOT NULL,
			disabled_service_ids JSONB,
			queries TEXT NOT NULL,
			script TEXT NOT NULL,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (name)
		)`,

		// Checks disabled in earlier versions are not carried over.
		`UPDATE settings SET settings = settings #- '{sass,disabled_advisors}'`,

		// Per-check interval overrides, replaced by Advisor schedules.
		`DROP TABLE IF EXISTS check_settings`,
	},
	128: {
		// Days are time.Weekday values and the time of day is HH:MM, both in UTC.
		`CREATE TABLE advisor_schedules (
			id VARCHAR NOT NULL,
			name VARCHAR NOT NULL CHECK (name <> ''),
			enabled BOOLEAN NOT NULL,
			days_of_week SMALLINT[] NOT NULL,
			time_of_day VARCHAR(5) NOT NULL,
			check_names VARCHAR[] NOT NULL,
			service_ids VARCHAR[] NOT NULL,
			email_mode VARCHAR NOT NULL,
			email_addresses VARCHAR[] NOT NULL,
			email_severities SMALLINT[] NOT NULL,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL,

			PRIMARY KEY (id)
		)`,
		`CREATE UNIQUE INDEX advisor_schedules_name_idx ON advisor_schedules (lower(name))`,
		// migrateDB creates the default schedule.
	},
	129: {
		`CREATE TABLE advisor_runs (
			id VARCHAR NOT NULL,
			triggered_by VARCHAR NOT NULL,
			status VARCHAR NOT NULL,
			check_names VARCHAR[],
			service_ids VARCHAR[],
			schedule_id VARCHAR REFERENCES advisor_schedules (id) ON DELETE SET NULL,
			schedule_name VARCHAR NOT NULL,
			scheduled_for TIMESTAMP,
			started_at TIMESTAMP NOT NULL,
			finished_at TIMESTAMP,
			planned_checks_count INTEGER NOT NULL,
			planned_services_count INTEGER NOT NULL,
			checks_count INTEGER NOT NULL,
			services_count INTEGER NOT NULL,
			findings_count INTEGER NOT NULL,
			errors_count INTEGER NOT NULL,
			severity_counts TEXT,

			PRIMARY KEY (id)
		)`,
		`CREATE INDEX advisor_runs_started_at_idx ON advisor_runs (started_at)`,
		`CREATE INDEX advisor_runs_schedule_id_idx ON advisor_runs (schedule_id)`,
		// At most one queued or running run, so claiming the run slot is a single
		// atomic insert on every HA node.
		`CREATE UNIQUE INDEX advisor_runs_active_idx ON advisor_runs ((true)) WHERE status IN ('queued', 'running')`,

		// Advisor schedules replace the interval settings; only the on/off switch carries over.
		`UPDATE settings SET settings = (settings - 'sass') || jsonb_build_object('advisors', jsonb_build_object('enabled', settings #> '{sass,enabled}'))`,
	},
	130: {
		`ALTER TABLE agents ADD COLUMN status_message TEXT`,
	},
	131: {
		`ALTER TABLE agents ADD COLUMN connection_id VARCHAR`,
	},
	{
		// Operations for MongoDB (PMM-15859): managed-cluster data model.
		`CREATE TABLE om_clusters (
  id               UUID PRIMARY KEY,
  name             TEXT NOT NULL,
  kind             TEXT NOT NULL CHECK (kind IN ('replica_set', 'sharded')),
  origin           TEXT NOT NULL CHECK (origin IN ('installed', 'imported')),
  status           TEXT NOT NULL CHECK (status IN ('installing', 'importing', 'monitored', 'managed', 'removing', 'removed')),
  mongo_cluster_id TEXT,
  state_version    INTEGER,
  created_by       TEXT NOT NULL,
  created_at       TIMESTAMPTZ NOT NULL,
  updated_at       TIMESTAMPTZ NOT NULL,
  removed_at       TIMESTAMPTZ,
  CHECK ((status = 'removed') = (removed_at IS NOT NULL))
)`,
		`CREATE UNIQUE INDEX om_clusters_live_mongo_cluster_id ON om_clusters (mongo_cluster_id)
  WHERE removed_at IS NULL AND mongo_cluster_id IS NOT NULL`,
		`CREATE FUNCTION om_clusters_origin_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.origin <> OLD.origin THEN
    RAISE EXCEPTION 'om_clusters.origin is set once' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_clusters_origin_fixed BEFORE UPDATE ON om_clusters
  FOR EACH ROW EXECUTE FUNCTION om_clusters_origin_fixed()`,
		`CREATE TABLE om_replica_sets (
  id             UUID PRIMARY KEY,
  cluster_id     UUID NOT NULL REFERENCES om_clusters (id),
  name           TEXT NOT NULL,
  replica_set_id TEXT,
  role           TEXT NOT NULL CHECK (role IN ('replica_set', 'shard', 'config')),
  created_at     TIMESTAMPTZ NOT NULL,
  removed_at     TIMESTAMPTZ,
  UNIQUE (cluster_id, id)
)`,
		`CREATE UNIQUE INDEX om_replica_sets_live_id ON om_replica_sets (replica_set_id)
  WHERE removed_at IS NULL AND replica_set_id IS NOT NULL`,
		`CREATE UNIQUE INDEX om_replica_sets_live_name ON om_replica_sets (cluster_id, name) WHERE removed_at IS NULL`,
		`CREATE TABLE om_operations (
  id                   UUID PRIMARY KEY,
  kind                 TEXT NOT NULL,
  kind_version         INTEGER NOT NULL,
  cluster_id           UUID REFERENCES om_clusters (id),
  parent_operation_id  UUID REFERENCES om_operations (id),
  status               TEXT NOT NULL CHECK (status IN ('checking', 'awaiting_confirmation', 'queued', 'running', 'cancelling',
                         'succeeded', 'failed', 'cancelled', 'rolled_back', 'abandoned',
                         'external')),

  version              INTEGER NOT NULL,
  params_revision      INTEGER NOT NULL,
  trigger              TEXT NOT NULL CHECK (trigger IN ('user', 'schedule', 'policy')),
  principal            JSONB NOT NULL,
  params               JSONB NOT NULL,
  report               JSONB,
  report_digest        TEXT,
  error_code           TEXT,
  error_fields         JSONB NOT NULL,
  state_version_before INTEGER,
  state_version_after  INTEGER,
  not_before           TIMESTAMPTZ,
  deadline_at          TIMESTAMPTZ,
  confirmed_by         TEXT,
  cancelled_by         TEXT,
  created_at           TIMESTAMPTZ NOT NULL,
  started_at           TIMESTAMPTZ,
  finished_at          TIMESTAMPTZ
)`,
		`CREATE INDEX om_operations_cluster ON om_operations (cluster_id, created_at DESC)`,
		`CREATE FUNCTION om_operations_cluster_set_once() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.cluster_id IS NOT NULL AND NEW.cluster_id IS DISTINCT FROM OLD.cluster_id THEN
    RAISE EXCEPTION 'om_operations.cluster_id is set once' USING ERRCODE = 'check_violation';
  END IF;
  -- On null -> a cluster (import confirm), no already-recorded child may belong to a different one.
  IF OLD.cluster_id IS NULL AND NEW.cluster_id IS NOT NULL THEN
    IF EXISTS (SELECT 1 FROM om_cluster_members WHERE (added_by_operation = NEW.id OR removed_by_operation = NEW.id) AND cluster_id <> NEW.cluster_id)
       OR EXISTS (SELECT 1 FROM om_owned_items WHERE (created_by_operation = NEW.id OR removed_by_operation = NEW.id) AND cluster_id <> NEW.cluster_id)
       OR EXISTS (SELECT 1 FROM om_cluster_states WHERE operation_id = NEW.id AND cluster_id <> NEW.cluster_id)
       OR EXISTS (SELECT 1 FROM om_secrets WHERE operation_id = NEW.id AND cluster_id IS NOT NULL AND cluster_id <> NEW.cluster_id)
       OR EXISTS (SELECT 1 FROM om_operations WHERE parent_operation_id = NEW.id AND cluster_id IS NOT NULL AND cluster_id <> NEW.cluster_id)
       OR EXISTS (SELECT 1 FROM om_operation_steps s WHERE s.operation_id = NEW.id AND s.target_kind = 'member'
                    AND NOT EXISTS (SELECT 1 FROM om_cluster_members m WHERE m.id = s.target_id::uuid AND m.cluster_id = NEW.cluster_id))
       OR EXISTS (SELECT 1 FROM om_locks l WHERE l.operation_id = NEW.id
                    AND ((l.resource_kind = 'cluster' AND l.resource_id <> NEW.cluster_id::text)
                      OR (l.resource_kind = 'member' AND NOT EXISTS (SELECT 1 FROM om_cluster_members m WHERE m.id = l.resource_id::uuid AND m.cluster_id = NEW.cluster_id)))) THEN
      RAISE EXCEPTION 'om_operations.cluster_id % conflicts with an already-recorded child', NEW.cluster_id USING ERRCODE = 'foreign_key_violation';
    END IF;
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_operations_cluster_set_once BEFORE UPDATE ON om_operations
  FOR EACH ROW EXECUTE FUNCTION om_operations_cluster_set_once()`,
		`CREATE TABLE om_cluster_states (
  cluster_id     UUID NOT NULL REFERENCES om_clusters (id),
  version        INTEGER NOT NULL CHECK (version > 0),
  schema_version INTEGER NOT NULL,
  document       JSONB NOT NULL,
  operation_id   UUID NOT NULL REFERENCES om_operations (id),
  created_at     TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (cluster_id, version)
)`,
		`CREATE FUNCTION om_cluster_states_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'om_cluster_states is append-only' USING ERRCODE = 'check_violation';
END $$`,
		`CREATE TRIGGER om_cluster_states_append_only BEFORE UPDATE OR DELETE ON om_cluster_states
  FOR EACH ROW EXECUTE FUNCTION om_cluster_states_append_only()`,
		`ALTER TABLE om_clusters ADD CONSTRAINT om_clusters_current_state
  FOREIGN KEY (id, state_version) REFERENCES om_cluster_states (cluster_id, version) DEFERRABLE INITIALLY DEFERRED`,
		`ALTER TABLE om_operations ADD CONSTRAINT om_operations_state_before
  FOREIGN KEY (cluster_id, state_version_before) REFERENCES om_cluster_states (cluster_id, version) DEFERRABLE INITIALLY DEFERRED`,
		`ALTER TABLE om_operations ADD CONSTRAINT om_operations_state_after
  FOREIGN KEY (cluster_id, state_version_after) REFERENCES om_cluster_states (cluster_id, version) DEFERRABLE INITIALLY DEFERRED`,
		`CREATE TABLE om_cluster_members (
  id                  UUID PRIMARY KEY,
  cluster_id          UUID NOT NULL REFERENCES om_clusters (id),
  replica_set_ref     UUID,
  process             TEXT NOT NULL CHECK (process IN ('mongod', 'mongos')),
  host                TEXT NOT NULL,
  rs_member_id        INTEGER,
  state               TEXT NOT NULL CHECK (state IN ('pending_add', 'accepted', 'pending_remove')),
  node_id             VARCHAR REFERENCES nodes (node_id) ON DELETE SET NULL,
  service_id          VARCHAR REFERENCES services (service_id) ON DELETE SET NULL,
  exporter_agent_id   VARCHAR REFERENCES agents (agent_id) ON DELETE SET NULL,
  added_by_operation  UUID NOT NULL REFERENCES om_operations (id),
  removed_by_operation UUID REFERENCES om_operations (id),
  created_at          TIMESTAMPTZ NOT NULL,
  removed_at          TIMESTAMPTZ,
  CHECK ((process = 'mongod') = (replica_set_ref IS NOT NULL AND rs_member_id IS NOT NULL)),
  UNIQUE (cluster_id, id)
)`,
		`ALTER TABLE om_cluster_members ADD CONSTRAINT om_cluster_members_replica_set_fk
  FOREIGN KEY (cluster_id, replica_set_ref) REFERENCES om_replica_sets (cluster_id, id) DEFERRABLE INITIALLY DEFERRED`,
		`CREATE UNIQUE INDEX om_members_live_rs_id ON om_cluster_members (replica_set_ref, rs_member_id) WHERE removed_at IS NULL`,
		`CREATE UNIQUE INDEX om_members_live_host ON om_cluster_members (cluster_id, host) WHERE removed_at IS NULL`,
		`CREATE UNIQUE INDEX om_members_live_service ON om_cluster_members (service_id) WHERE removed_at IS NULL AND service_id IS NOT NULL`,
		`CREATE INDEX om_members_node ON om_cluster_members (node_id) WHERE node_id IS NOT NULL`,
		`CREATE TABLE om_secrets (
  id              UUID PRIMARY KEY,
  purpose         TEXT NOT NULL,
  discriminator   TEXT,
  cluster_id      UUID REFERENCES om_clusters (id),
  replica_set_ref UUID,
  operation_id    UUID REFERENCES om_operations (id),
  owner_kind      TEXT,
  generation      TEXT NOT NULL CHECK (generation IN ('current', 'pending', 'retired')),
  username        TEXT,
  payload         TEXT NOT NULL,
  created_at      TIMESTAMPTZ NOT NULL,
  rotated_at      TIMESTAMPTZ,
  expires_at      TIMESTAMPTZ,
  CHECK (cluster_id IS NOT NULL OR operation_id IS NOT NULL OR owner_kind IS NOT NULL OR (purpose = 'setting' AND discriminator IS NOT NULL)),
  CHECK (replica_set_ref IS NULL OR cluster_id IS NOT NULL),
  CHECK (generation <> 'pending' OR operation_id IS NOT NULL),
  CHECK (purpose <> 'administrator' OR (operation_id IS NOT NULL AND cluster_id IS NULL AND expires_at IS NOT NULL)),
  CHECK ((discriminator IS NOT NULL) = (purpose = 'setting')),
  UNIQUE (cluster_id, id)
)`,
		`ALTER TABLE om_secrets ADD CONSTRAINT om_secrets_replica_set_fk
  FOREIGN KEY (cluster_id, replica_set_ref) REFERENCES om_replica_sets (cluster_id, id) DEFERRABLE INITIALLY DEFERRED`,
		`CREATE UNIQUE INDEX om_secrets_current ON om_secrets
  (purpose, cluster_id, COALESCE(replica_set_ref, '00000000-0000-0000-0000-000000000000'), COALESCE(discriminator, ''))
  WHERE generation = 'current' AND cluster_id IS NOT NULL`,
		`CREATE UNIQUE INDEX om_secrets_current_global ON om_secrets
  (purpose, COALESCE(discriminator, ''))
  WHERE generation = 'current' AND cluster_id IS NULL AND operation_id IS NULL`,
		`CREATE TABLE om_owned_items (
  id                   UUID PRIMARY KEY,
  cluster_id           UUID NOT NULL REFERENCES om_clusters (id),
  replica_set_ref      UUID,
  member_id            UUID,
  kind                 TEXT NOT NULL,
  natural_key          TEXT NOT NULL,
  action               TEXT NOT NULL CHECK (action IN ('created', 'adopted', 'changed', 'handed_over')),
  purpose              TEXT NOT NULL,
  state                TEXT NOT NULL CHECK (state IN ('planned', 'present', 'removed')),
  spec                 JSONB NOT NULL,
  before               JSONB,
  before_secret_id     UUID,
  on_release           TEXT NOT NULL CHECK (on_release IN ('remove', 'revert', 'keep', 'ask')),
  secret_id            UUID,
  created_by_operation UUID NOT NULL REFERENCES om_operations (id),
  removed_by_operation UUID REFERENCES om_operations (id),
  created_at           TIMESTAMPTZ NOT NULL,
  updated_at           TIMESTAMPTZ NOT NULL,
  CHECK ((kind IN ('user', 'role')) = (replica_set_ref IS NOT NULL)),
  CHECK (kind NOT IN ('file', 'unit_dropin') OR member_id IS NOT NULL),
  CHECK ((action = 'changed') = (kind = 'change')),
  CHECK (kind <> 'change' OR state = 'removed' OR before IS NOT NULL OR before_secret_id IS NOT NULL),
  CHECK (state <> 'removed' OR before_secret_id IS NULL)
)`,
		`CREATE UNIQUE INDEX om_owned_items_live ON om_owned_items
  (cluster_id, kind, COALESCE(replica_set_ref, '00000000-0000-0000-0000-000000000000'),
   COALESCE(member_id, '00000000-0000-0000-0000-000000000000'), natural_key)
  WHERE state <> 'removed'`,
		`ALTER TABLE om_owned_items
  ADD CONSTRAINT om_owned_items_replica_set_fk FOREIGN KEY (cluster_id, replica_set_ref)
    REFERENCES om_replica_sets (cluster_id, id) DEFERRABLE INITIALLY DEFERRED,
  ADD CONSTRAINT om_owned_items_member_fk FOREIGN KEY (cluster_id, member_id)
    REFERENCES om_cluster_members (cluster_id, id) DEFERRABLE INITIALLY DEFERRED,
  ADD CONSTRAINT om_owned_items_secret_fk FOREIGN KEY (cluster_id, secret_id)
    REFERENCES om_secrets (cluster_id, id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED,
  ADD CONSTRAINT om_owned_items_before_secret_fk FOREIGN KEY (cluster_id, before_secret_id)
    REFERENCES om_secrets (cluster_id, id) ON DELETE RESTRICT DEFERRABLE INITIALLY DEFERRED`,
		// Emulates ON DELETE SET NULL (secret_id) on the composite FK above, which needs
		// PostgreSQL 15; external PostgreSQL 14 is still supported.
		`CREATE FUNCTION om_owned_items_clear_secret() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  UPDATE om_owned_items SET secret_id = NULL WHERE cluster_id = OLD.cluster_id AND secret_id = OLD.id;
  RETURN OLD;
END $$`,
		`CREATE TRIGGER om_secrets_clear_owned_item_secret BEFORE DELETE ON om_secrets
  FOR EACH ROW EXECUTE FUNCTION om_owned_items_clear_secret()`,
		`CREATE FUNCTION om_assert_op_cluster(row_cluster UUID, op UUID) RETURNS void LANGUAGE plpgsql AS $$
DECLARE opc UUID;
BEGIN
  IF op IS NULL OR row_cluster IS NULL THEN RETURN; END IF;
  SELECT cluster_id INTO opc FROM om_operations WHERE id = op FOR NO KEY UPDATE;
  IF opc IS NOT NULL AND opc <> row_cluster THEN
    RAISE EXCEPTION 'operation % belongs to cluster %, not %', op, opc, row_cluster USING ERRCODE = 'foreign_key_violation';
  END IF;
END $$`,
		`CREATE FUNCTION om_cluster_members_op_cluster() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' OR NEW.added_by_operation IS DISTINCT FROM OLD.added_by_operation THEN
    PERFORM om_assert_op_cluster(NEW.cluster_id, NEW.added_by_operation);
  END IF;
  IF TG_OP = 'INSERT' OR NEW.removed_by_operation IS DISTINCT FROM OLD.removed_by_operation THEN
    PERFORM om_assert_op_cluster(NEW.cluster_id, NEW.removed_by_operation);
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_cluster_members_op_cluster BEFORE INSERT OR UPDATE ON om_cluster_members
  FOR EACH ROW EXECUTE FUNCTION om_cluster_members_op_cluster()`,
		`CREATE FUNCTION om_owned_items_op_cluster() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' OR NEW.created_by_operation IS DISTINCT FROM OLD.created_by_operation THEN
    PERFORM om_assert_op_cluster(NEW.cluster_id, NEW.created_by_operation);
  END IF;
  IF TG_OP = 'INSERT' OR NEW.removed_by_operation IS DISTINCT FROM OLD.removed_by_operation THEN
    PERFORM om_assert_op_cluster(NEW.cluster_id, NEW.removed_by_operation);
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_owned_items_op_cluster BEFORE INSERT OR UPDATE ON om_owned_items
  FOR EACH ROW EXECUTE FUNCTION om_owned_items_op_cluster()`,
		`CREATE FUNCTION om_cluster_states_op_cluster() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM om_assert_op_cluster(NEW.cluster_id, NEW.operation_id);
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_cluster_states_op_cluster BEFORE INSERT ON om_cluster_states
  FOR EACH ROW EXECUTE FUNCTION om_cluster_states_op_cluster()`,
		`CREATE FUNCTION om_secrets_op_cluster() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' OR NEW.operation_id IS DISTINCT FROM OLD.operation_id THEN
    PERFORM om_assert_op_cluster(NEW.cluster_id, NEW.operation_id);
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_secrets_op_cluster BEFORE INSERT OR UPDATE ON om_secrets
  FOR EACH ROW EXECUTE FUNCTION om_secrets_op_cluster()`,
		`CREATE FUNCTION om_operations_parent_cluster() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.parent_operation_id = NEW.id THEN
    RAISE EXCEPTION 'operation % cannot be its own parent', NEW.id USING ERRCODE = 'check_violation';
  END IF;
  -- Only when the reference or this op's cluster changes - not on an ordinary status/version update,
  -- so a transition never locks the parent row (keeps the fence from widening into a deadlock surface).
  IF TG_OP = 'INSERT'
     OR NEW.parent_operation_id IS DISTINCT FROM OLD.parent_operation_id
     OR NEW.cluster_id IS DISTINCT FROM OLD.cluster_id THEN
    PERFORM om_assert_op_cluster(NEW.cluster_id, NEW.parent_operation_id);
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_operations_parent_cluster BEFORE INSERT OR UPDATE ON om_operations
  FOR EACH ROW EXECUTE FUNCTION om_operations_parent_cluster()`,
		`CREATE FUNCTION om_cluster_members_cluster_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.cluster_id IS DISTINCT FROM OLD.cluster_id OR NEW.id IS DISTINCT FROM OLD.id THEN
    RAISE EXCEPTION 'om_cluster_members.id and cluster_id are immutable' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_cluster_members_cluster_immutable BEFORE UPDATE ON om_cluster_members
  FOR EACH ROW EXECUTE FUNCTION om_cluster_members_cluster_immutable()`,
		`CREATE FUNCTION om_replica_sets_cluster_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.cluster_id IS DISTINCT FROM OLD.cluster_id OR NEW.id IS DISTINCT FROM OLD.id THEN
    RAISE EXCEPTION 'om_replica_sets.id and cluster_id are immutable' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_replica_sets_cluster_immutable BEFORE UPDATE ON om_replica_sets
  FOR EACH ROW EXECUTE FUNCTION om_replica_sets_cluster_immutable()`,
		`CREATE FUNCTION om_secrets_cluster_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.cluster_id IS DISTINCT FROM OLD.cluster_id THEN
    RAISE EXCEPTION 'om_secrets.cluster_id is immutable' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_secrets_cluster_immutable BEFORE UPDATE ON om_secrets
  FOR EACH ROW EXECUTE FUNCTION om_secrets_cluster_immutable()`,
		`CREATE FUNCTION om_owned_items_cluster_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.cluster_id IS DISTINCT FROM OLD.cluster_id THEN
    RAISE EXCEPTION 'om_owned_items.cluster_id is immutable' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_owned_items_cluster_immutable BEFORE UPDATE ON om_owned_items
  FOR EACH ROW EXECUTE FUNCTION om_owned_items_cluster_immutable()`,
		`CREATE TABLE om_settings (
  id         UUID PRIMARY KEY,
  key        TEXT NOT NULL,
  cluster_id UUID REFERENCES om_clusters (id),
  value      JSONB NOT NULL,
  updated_by TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
)`,
		`CREATE UNIQUE INDEX om_settings_global ON om_settings (key) WHERE cluster_id IS NULL`,
		`CREATE UNIQUE INDEX om_settings_cluster ON om_settings (key, cluster_id) WHERE cluster_id IS NOT NULL`,
		`CREATE TABLE om_leader_lease (
  singleton  BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),
  epoch      BIGINT NOT NULL DEFAULT 1,
  holder     TEXT,
  expires_at TIMESTAMPTZ
)`,
		`INSERT INTO om_leader_lease (singleton, epoch) VALUES (true, 1)`,
		`CREATE FUNCTION om_acquire_leader_lease(who TEXT, ttl INTERVAL) RETURNS BIGINT LANGUAGE plpgsql AS $$
DECLARE e BIGINT;
BEGIN
  -- Keep the epoch only on a live renewal by the same holder; advance it on a takeover AND on a
  -- same-holder reacquire after the lease expired (the holder cannot be sure no one acted in the gap).
  UPDATE om_leader_lease
     SET epoch = CASE WHEN holder = who AND expires_at IS NOT NULL AND expires_at > clock_timestamp() THEN epoch ELSE epoch + 1 END,
         holder = who, expires_at = clock_timestamp() + ttl
   WHERE singleton
   RETURNING epoch INTO e;
  RETURN e;
END $$`,
		`CREATE TABLE om_operation_steps (
  id              UUID PRIMARY KEY,
  operation_id    UUID NOT NULL REFERENCES om_operations (id),
  target_kind     TEXT NOT NULL CHECK (target_kind IN ('member', 'replica_set', 'node', 'run')),
  target_id       TEXT NOT NULL,
  phase           TEXT NOT NULL,
  step            TEXT NOT NULL,
  attempt         INTEGER NOT NULL CHECK (attempt > 0),
  idempotency_key TEXT NOT NULL UNIQUE,
  epoch           BIGINT NOT NULL,
  status          TEXT NOT NULL CHECK (status IN ('planned', 'dispatching', 'running', 'succeeded', 'failed', 'unknown')),
  result          JSONB,
  task_history_id TEXT,
  dispatched_at   TIMESTAMPTZ,
  finished_at     TIMESTAMPTZ,
  UNIQUE (operation_id, target_kind, target_id, phase, step, attempt)
)`,
		`CREATE FUNCTION om_operation_steps_target_scope() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE opc UUID;
BEGIN
  IF NEW.target_kind = 'run' THEN
    IF NEW.target_id <> NEW.operation_id::text THEN
      RAISE EXCEPTION 'run-level step % must target its own operation', NEW.id USING ERRCODE = 'foreign_key_violation';
    END IF;
  ELSIF NEW.target_kind = 'member' THEN
    IF NEW.target_id <> NEW.target_id::uuid::text THEN
      RAISE EXCEPTION 'step target_id % is not canonical UUID text', NEW.target_id USING ERRCODE = 'check_violation';
    END IF;
    SELECT cluster_id INTO opc FROM om_operations WHERE id = NEW.operation_id;
    IF opc IS NOT NULL AND NOT EXISTS (SELECT 1 FROM om_cluster_members WHERE id = NEW.target_id::uuid AND cluster_id = opc AND removed_at IS NULL) THEN
      RAISE EXCEPTION 'step % targets a member not live in operation cluster %', NEW.id, opc USING ERRCODE = 'foreign_key_violation';
    END IF;
  ELSIF NEW.target_kind = 'replica_set' THEN
    IF NEW.target_id <> NEW.target_id::uuid::text THEN
      RAISE EXCEPTION 'step target_id % is not canonical UUID text', NEW.target_id USING ERRCODE = 'check_violation';
    END IF;
    SELECT cluster_id INTO opc FROM om_operations WHERE id = NEW.operation_id;
    IF opc IS NOT NULL AND NOT EXISTS (SELECT 1 FROM om_replica_sets WHERE id = NEW.target_id::uuid AND cluster_id = opc AND removed_at IS NULL) THEN
      RAISE EXCEPTION 'step % targets a replica set not live in operation cluster %', NEW.id, opc USING ERRCODE = 'foreign_key_violation';
    END IF;
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_operation_steps_target_scope BEFORE INSERT ON om_operation_steps
  FOR EACH ROW EXECUTE FUNCTION om_operation_steps_target_scope()`,
		`CREATE FUNCTION om_operation_steps_identity_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.operation_id <> OLD.operation_id OR NEW.target_kind <> OLD.target_kind OR NEW.target_id <> OLD.target_id
     OR NEW.phase <> OLD.phase OR NEW.step <> OLD.step OR NEW.attempt <> OLD.attempt
     OR NEW.idempotency_key <> OLD.idempotency_key OR NEW.epoch <> OLD.epoch THEN
    RAISE EXCEPTION 'om_operation_steps identity columns are immutable' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_operation_steps_identity_immutable BEFORE UPDATE ON om_operation_steps
  FOR EACH ROW EXECUTE FUNCTION om_operation_steps_identity_immutable()`,
		`CREATE TABLE om_attention (
  cluster_id   UUID NOT NULL REFERENCES om_clusters (id),
  reason       TEXT NOT NULL,
  subject_kind TEXT NOT NULL CHECK (subject_kind IN ('cluster', 'replica_set', 'member')),
  subject_id   UUID NOT NULL,
  path         TEXT NOT NULL DEFAULT '',
  detail       JSONB NOT NULL DEFAULT '{}',
  evidence     JSONB NOT NULL DEFAULT '{}',
  observed_at  TIMESTAMPTZ NOT NULL,
  resolved_at  TIMESTAMPTZ,
  since        TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (cluster_id, reason, subject_kind, subject_id, path)
)`,
		`CREATE FUNCTION om_attention_upsert(c UUID, r TEXT, sk TEXT, sid UUID, p TEXT, d JSONB, ev JSONB, obs TIMESTAMPTZ)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE n integer;
BEGIN
  INSERT INTO om_attention AS a (cluster_id, reason, subject_kind, subject_id, path, detail, evidence, observed_at)
  VALUES (c, r, sk, sid, p, d, ev, obs)
  ON CONFLICT (cluster_id, reason, subject_kind, subject_id, path) DO UPDATE
    SET detail = EXCLUDED.detail, evidence = EXCLUDED.evidence, observed_at = EXCLUDED.observed_at, resolved_at = NULL
    WHERE a.observed_at < EXCLUDED.observed_at;
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n > 0;
END $$`,
		`CREATE FUNCTION om_attention_clear(c UUID, r TEXT, sk TEXT, sid UUID, p TEXT, obs TIMESTAMPTZ)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE n integer;
BEGIN
  UPDATE om_attention
     SET resolved_at = obs, observed_at = obs
   WHERE cluster_id = c AND reason = r AND subject_kind = sk AND subject_id = sid AND path = p
     AND observed_at < obs;
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n > 0;
END $$`,
		`CREATE FUNCTION om_attention_subject_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.subject_kind = 'cluster' THEN
    IF NEW.subject_id <> NEW.cluster_id THEN
      RAISE EXCEPTION 'attention subject % is not cluster %', NEW.subject_id, NEW.cluster_id USING ERRCODE = 'foreign_key_violation';
    END IF;
  ELSIF NEW.subject_kind = 'replica_set' THEN
    IF NOT EXISTS (SELECT 1 FROM om_replica_sets WHERE id = NEW.subject_id AND cluster_id = NEW.cluster_id AND removed_at IS NULL) THEN
      RAISE EXCEPTION 'attention subject % is not a live replica set of cluster %', NEW.subject_id, NEW.cluster_id USING ERRCODE = 'foreign_key_violation';
    END IF;
  ELSIF NEW.subject_kind = 'member' THEN
    IF NOT EXISTS (SELECT 1 FROM om_cluster_members WHERE id = NEW.subject_id AND cluster_id = NEW.cluster_id AND removed_at IS NULL) THEN
      RAISE EXCEPTION 'attention subject % is not a live member of cluster %', NEW.subject_id, NEW.cluster_id USING ERRCODE = 'foreign_key_violation';
    END IF;
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_attention_subject_check BEFORE INSERT OR UPDATE ON om_attention
  FOR EACH ROW EXECUTE FUNCTION om_attention_subject_check()`,
		`CREATE TABLE om_lock_resources (
  resource_kind TEXT NOT NULL,
  resource_id   TEXT NOT NULL,
  version       BIGINT NOT NULL,
  PRIMARY KEY (resource_kind, resource_id)
)`,
		`CREATE TABLE om_locks (
  resource_kind TEXT NOT NULL,
  resource_id   TEXT NOT NULL,
  operation_id  UUID NOT NULL REFERENCES om_operations (id),
  mode          TEXT NOT NULL CHECK (mode IN ('shared', 'exclusive')),
  acquired_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (resource_kind, resource_id, operation_id),
  FOREIGN KEY (resource_kind, resource_id) REFERENCES om_lock_resources (resource_kind, resource_id)
)`,
		`CREATE FUNCTION om_locks_check() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE holder RECORD;
BEGIN
  INSERT INTO om_lock_resources AS r (resource_kind, resource_id, version) VALUES (NEW.resource_kind, NEW.resource_id, 1)
    ON CONFLICT (resource_kind, resource_id) DO UPDATE SET version = r.version + 1;
  SELECT operation_id, mode INTO holder FROM om_locks
   WHERE resource_kind = NEW.resource_kind AND resource_id = NEW.resource_id AND operation_id <> NEW.operation_id
     AND (NEW.mode = 'exclusive' OR mode = 'exclusive')
   LIMIT 1;
  IF FOUND THEN
    RAISE EXCEPTION 'lock conflict on % %', NEW.resource_kind, NEW.resource_id
      USING ERRCODE = 'lock_not_available',
            DETAIL = format('holder_operation_id=%s;holder_mode=%s;requested_mode=%s', holder.operation_id, holder.mode, NEW.mode);
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_locks_check BEFORE INSERT ON om_locks FOR EACH ROW EXECUTE FUNCTION om_locks_check()`,
		`CREATE FUNCTION om_locks_scope() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE opc UUID;
BEGIN
  -- A cluster/member resource_id must be canonical UUID text, so two spellings of one id cannot
  -- become two lock rows (two exclusive holders of the same member).
  IF NEW.resource_kind IN ('cluster', 'member') AND NEW.resource_id <> NEW.resource_id::uuid::text THEN
    RAISE EXCEPTION 'lock resource_id % is not canonical UUID text', NEW.resource_id USING ERRCODE = 'check_violation';
  END IF;
  SELECT cluster_id INTO opc FROM om_operations WHERE id = NEW.operation_id;
  IF opc IS NULL THEN RETURN NEW; END IF;
  IF NEW.resource_kind = 'cluster' AND NEW.resource_id <> opc::text THEN
    RAISE EXCEPTION 'operation (cluster %) cannot lock cluster %', opc, NEW.resource_id USING ERRCODE = 'foreign_key_violation';
  ELSIF NEW.resource_kind = 'member'
        AND NOT EXISTS (SELECT 1 FROM om_cluster_members WHERE id = NEW.resource_id::uuid AND cluster_id = opc) THEN
    RAISE EXCEPTION 'operation (cluster %) cannot lock member % of another cluster', opc, NEW.resource_id USING ERRCODE = 'foreign_key_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_locks_a_scope BEFORE INSERT ON om_locks FOR EACH ROW EXECUTE FUNCTION om_locks_scope()`,
		`CREATE FUNCTION om_locks_mode_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.mode <> OLD.mode THEN
    RAISE EXCEPTION 'om_locks.mode is immutable; release and re-acquire' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER om_locks_mode_immutable BEFORE UPDATE ON om_locks FOR EACH ROW EXECUTE FUNCTION om_locks_mode_immutable()`,
		`CREATE FUNCTION om_acquire_locks(op UUID, resources TEXT[][]) RETURNS void LANGUAGE plpgsql AS $$
DECLARE r RECORD;
BEGIN
  FOR r IN SELECT resources[i][1] AS k, resources[i][2] AS id, resources[i][3] AS m
             FROM generate_subscripts(resources, 1) AS i ORDER BY 1, 2 LOOP
    INSERT INTO om_locks (resource_kind, resource_id, operation_id, mode) VALUES (r.k, r.id, op, r.m);
  END LOOP;
END $$`,
	},
	{
		`ALTER TABLE om_clusters ADD COLUMN cleanup_abandoned BOOLEAN NOT NULL DEFAULT false`,
		`ALTER TABLE om_clusters ALTER COLUMN cleanup_abandoned DROP DEFAULT`,
	},
	{
		// Operations for MongoDB (PMM-15859): the generic destructive-confirm phrase and the
		// residual-hosts record an abandoned operation carries.
		`ALTER TABLE om_operations ADD COLUMN confirm_phrase TEXT`,
		`ALTER TABLE om_operations ADD COLUMN residual_hosts JSONB`,
	},
	{
		// Operations for MongoDB (PMM-15859): install's durable automation user credential,
		// delivered to the host the way the monitoring and admin user credentials are.
		`ALTER TABLE om_bootstrap_secrets ADD COLUMN automation_username VARCHAR NOT NULL DEFAULT ''`,
		`ALTER TABLE om_bootstrap_secrets ADD COLUMN automation_password VARCHAR NOT NULL DEFAULT ''`,
		`ALTER TABLE om_bootstrap_secrets ALTER COLUMN automation_username DROP DEFAULT, ALTER COLUMN automation_password DROP DEFAULT`,
	},
	{
		// Operations for MongoDB (PMM-15859): projects group managed clusters by configuration
		// scope; the Default project is always present and seeded here.
		`CREATE TABLE om_projects (
  id         UUID PRIMARY KEY,
  name       TEXT NOT NULL,
  is_default BOOLEAN NOT NULL,
  created_by TEXT,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  removed_at TIMESTAMPTZ
)`,
		`CREATE UNIQUE INDEX om_projects_live_name ON om_projects (name) WHERE removed_at IS NULL`,
		`CREATE UNIQUE INDEX om_projects_one_default ON om_projects (is_default) WHERE is_default AND removed_at IS NULL`,
		`INSERT INTO om_projects (id, name, is_default, created_at, updated_at) VALUES ('00000000-0000-0000-0000-000000000001', 'Default', true, now(), now())`,
	},
	{
		// Operations for MongoDB (PMM-15859): every managed cluster belongs to a project; backfill
		// existing rows to Default, then drop the default so reform writes the column.
		`ALTER TABLE om_clusters ADD COLUMN project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001' REFERENCES om_projects (id)`,
		`ALTER TABLE om_clusters ALTER COLUMN project_id DROP DEFAULT`,
		`CREATE INDEX om_clusters_project_id ON om_clusters (project_id)`,
	},
	{
		// Operations for MongoDB (PMM-15859): a setting may be scoped to a project; the global
		// unique index excludes project rows, and a row is at most one of cluster or project.
		`ALTER TABLE om_settings ADD COLUMN project_id UUID REFERENCES om_projects (id)`,
		`ALTER TABLE om_settings ADD CONSTRAINT om_settings_scope_ck CHECK (num_nonnulls(cluster_id, project_id) <= 1)`,
		`DROP INDEX om_settings_global`,
		`CREATE UNIQUE INDEX om_settings_global ON om_settings (key) WHERE cluster_id IS NULL AND project_id IS NULL`,
		`CREATE UNIQUE INDEX om_settings_project ON om_settings (key, project_id) WHERE project_id IS NOT NULL`,
	},
	{
		// Operations for MongoDB (PMM-15859): a secret setting may be project-scoped, so the
		// one-current global index excludes project rows and projects get their own index.
		`ALTER TABLE om_secrets ADD COLUMN project_id UUID REFERENCES om_projects (id)`,
		`DROP INDEX om_secrets_current_global`,
		`CREATE UNIQUE INDEX om_secrets_current_global ON om_secrets
  (purpose, COALESCE(discriminator, ''))
  WHERE generation = 'current' AND cluster_id IS NULL AND project_id IS NULL AND operation_id IS NULL`,
		`CREATE UNIQUE INDEX om_secrets_current_project ON om_secrets
  (purpose, project_id, COALESCE(discriminator, ''))
  WHERE generation = 'current' AND cluster_id IS NULL AND project_id IS NOT NULL AND operation_id IS NULL`,
	},
	{
		// Operations for MongoDB (PMM-16016): record which members are arbiters, so the UI and a
		// per-member operation can tell an arbiter apart from a data-bearing mongod.
		`ALTER TABLE om_cluster_members ADD COLUMN is_arbiter BOOLEAN NOT NULL DEFAULT false`,
		`ALTER TABLE om_cluster_members ALTER COLUMN is_arbiter DROP DEFAULT`,
	},
	{
		// Operations for MongoDB (PMM-16079): the instant an explicit resume asks for a fresh member scan,
		// so the driver judges a member only on a reading collected after it, never one from before the fix.
		`ALTER TABLE om_operations ADD COLUMN rescan_requested_at TIMESTAMPTZ`,
	},
	{
		// Operations for MongoDB (PMM-16016): an import holds in verify_pending once its checks pass,
		// while the operator runs the shown createUser command, before it can be confirmed.
		`ALTER TABLE om_operations DROP CONSTRAINT om_operations_status_check`,
		`ALTER TABLE om_operations ADD CONSTRAINT om_operations_status_check CHECK (status IN (
  'checking', 'verify_pending', 'awaiting_confirmation', 'queued', 'running', 'cancelling',
  'succeeded', 'failed', 'cancelled', 'rolled_back', 'abandoned', 'external'))`,
	},
	{
		// Operations for MongoDB: a resume stamps its in-flight steps with the current leader epoch, so a step's
		// epoch may rise while the step is in flight; it never falls and the other identity columns never change.
		`CREATE OR REPLACE FUNCTION om_operation_steps_identity_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.operation_id <> OLD.operation_id OR NEW.target_kind <> OLD.target_kind OR NEW.target_id <> OLD.target_id
     OR NEW.phase <> OLD.phase OR NEW.step <> OLD.step OR NEW.attempt <> OLD.attempt
     OR NEW.idempotency_key <> OLD.idempotency_key THEN
    RAISE EXCEPTION 'om_operation_steps identity columns are immutable' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.epoch <> OLD.epoch AND (NEW.epoch < OLD.epoch OR OLD.status NOT IN ('dispatching', 'running', 'unknown')) THEN
    RAISE EXCEPTION 'om_operation_steps epoch rises only while the step is in flight' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$`,
	},
	{
		`CREATE TABLE om_backups (
  id UUID PRIMARY KEY,
  cluster_id UUID NOT NULL REFERENCES om_clusters (id),
  name TEXT NOT NULL CHECK (name ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$'),
  backup_type TEXT NOT NULL CHECK (backup_type IN ('logical', 'physical', 'incremental', 'external')),
  origin TEXT NOT NULL CHECK (origin IN ('on_demand', 'found')),
  operation_id UUID REFERENCES om_operations (id),
  status TEXT NOT NULL CHECK (status IN ('running', 'done', 'failed', 'cancelled', 'missing', 'deleted')),
  pbm_status TEXT NOT NULL,
  size_bytes BIGINT,
  started_at TIMESTAMPTZ,
  finished_at TIMESTAMPTZ,
  restore_to TIMESTAMPTZ,
  pbm_version TEXT,
  mongodb_version TEXT,
  warnings JSONB NOT NULL,
  first_seen_at TIMESTAMPTZ NOT NULL,
  last_seen_at TIMESTAMPTZ,
  missing_since TIMESTAMPTZ,
  delete_operation_id UUID REFERENCES om_operations (id),
  deleted_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
)`,
		`CREATE UNIQUE INDEX om_backups_cluster_name ON om_backups (cluster_id, name)`,
		`CREATE INDEX om_backups_listed ON om_backups (cluster_id, started_at DESC) WHERE deleted_at IS NULL`,
		`CREATE TABLE om_backup_manifests (
  backup_id UUID PRIMARY KEY REFERENCES om_backups (id),
  namespaces_source TEXT NOT NULL CHECK (namespaces_source IN ('archive', 'live')),
  manifest JSONB NOT NULL,
  namespace_count INTEGER NOT NULL,
  index_count INTEGER NOT NULL,
  truncated BOOLEAN NOT NULL,
  captured_at TIMESTAMPTZ NOT NULL
)`,
	},
	{
		// Operations for MongoDB: what a check of a restore found, and the users and roles a cluster had after a backup.
		`ALTER TABLE om_backup_manifests ADD COLUMN users JSONB, ADD COLUMN roles JSONB,
  ADD COLUMN structure_changes_after INTEGER, ADD COLUMN account_changes_after INTEGER`,
		`CREATE TABLE om_restore_checks (
  operation_id UUID PRIMARY KEY REFERENCES om_operations (id),
  backup_id UUID NOT NULL,
  cluster_id UUID NOT NULL REFERENCES om_clusters (id),
  reading JSONB,
  report JSONB,
  captured_at TIMESTAMPTZ NOT NULL
)`,
	},
	{
		// Operations for MongoDB: the namespaces that came or went while a backup ran.
		`ALTER TABLE om_backup_manifests ADD COLUMN changed_during JSONB`,
	},
	{
		// Operations for MongoDB: the blocks of application writes PMM put on clusters for a restore.
		`CREATE TABLE om_write_blocks (
  cluster_id UUID PRIMARY KEY REFERENCES om_clusters (id),
  operation_id UUID NOT NULL REFERENCES om_operations (id),
  intended_at TIMESTAMPTZ NOT NULL,
  on_since TIMESTAMPTZ
)`,
	},
	{
		// Operations for MongoDB: the restores of backups and how far each got.
		`CREATE TABLE om_restores (
  operation_id UUID PRIMARY KEY REFERENCES om_operations (id),
  cluster_id UUID NOT NULL REFERENCES om_clusters (id),
  backup_id UUID NOT NULL,
  backup_name TEXT NOT NULL,
  state TEXT NOT NULL CONSTRAINT om_restores_state_check CHECK (state IN ('planned', 'sending', 'running', 'done', 'failed', 'lost',
    'unfenced', 'not_started', 'unknown')),
  pbm_name TEXT,
  data_dropped BOOLEAN NOT NULL,
  agents_off JSONB,
  progress JSONB,
  comparison JSONB,
  started_at TIMESTAMPTZ,
  finished_at TIMESTAMPTZ,
  updated_at TIMESTAMPTZ NOT NULL
)`,
		`CREATE INDEX om_restores_cluster_idx ON om_restores (cluster_id)`,
		`CREATE TABLE om_restore_commands (
  cluster_id UUID PRIMARY KEY REFERENCES om_clusters (id),
  recorded JSONB NOT NULL
)`,
	},
	{
		// Operations for MongoDB: the operation that replaced an abandoned one.
		`ALTER TABLE om_operations ADD COLUMN superseded_by UUID REFERENCES om_operations (id)`,
	},
	{
		// Operations for MongoDB: the namespaces that were renamed or dropped while a backup ran.
		`ALTER TABLE om_backup_manifests ADD COLUMN namespaces_at_risk JSONB, ADD COLUMN restore_may_stop JSONB`,
	},
	{
		// Operations for MongoDB: the named backup policies and their rules.
		`CREATE TABLE om_backup_policies (
  id UUID PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL,
  enabled BOOLEAN NOT NULL,
  version BIGINT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  removed_at TIMESTAMPTZ
)`,
		`CREATE UNIQUE INDEX om_backup_policies_live_name ON om_backup_policies (name) WHERE removed_at IS NULL`,
		`CREATE TABLE om_backup_policy_rules (
  id UUID PRIMARY KEY,
  policy_id UUID NOT NULL REFERENCES om_backup_policies (id),
  position INTEGER NOT NULL,
  name TEXT NOT NULL,
  enabled BOOLEAN NOT NULL,
  cron TEXT NOT NULL,
  time_zone TEXT NOT NULL,
  backup_type TEXT NOT NULL CONSTRAINT om_backup_policy_rules_type_ck CHECK (backup_type = 'logical'),
  keep_last INTEGER CONSTRAINT om_backup_policy_rules_keep_last_ck CHECK (keep_last >= 1),
  keep_days INTEGER CONSTRAINT om_backup_policy_rules_keep_days_ck CHECK (keep_days >= 1),
  start_limit_minutes INTEGER NOT NULL CONSTRAINT om_backup_policy_rules_start_limit_ck CHECK (start_limit_minutes BETWEEN 15 AND 1440),
  schedule_since TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  removed_at TIMESTAMPTZ,
  CONSTRAINT om_backup_policy_rules_retention_ck CHECK (num_nonnulls(keep_last, keep_days) = 1)
)`,
		`CREATE INDEX om_backup_policy_rules_policy ON om_backup_policy_rules (policy_id, position)`,
	},
	{
		// Operations for MongoDB: since when a rule applies to a cluster, without a foreign key to the cluster, as inserting
		// one would lock the cluster after the schedules; what became of each due time; and the rule a backup is kept by.
		`CREATE TABLE om_backup_schedules (
  id UUID PRIMARY KEY,
  cluster_id UUID NOT NULL,
  rule_id UUID NOT NULL REFERENCES om_backup_policy_rules (id),
  active_since TIMESTAMPTZ NOT NULL,
  CONSTRAINT om_backup_schedules_cluster_rule UNIQUE (cluster_id, rule_id)
)`,
		`CREATE TABLE om_backup_schedule_runs (
  id UUID PRIMARY KEY,
  cluster_id UUID NOT NULL REFERENCES om_clusters (id),
  rule_id UUID NOT NULL REFERENCES om_backup_policy_rules (id),
  due_at TIMESTAMPTZ NOT NULL,
  start_by TIMESTAMPTZ NOT NULL,
  state TEXT NOT NULL CONSTRAINT om_backup_schedule_runs_state_ck CHECK (state IN ('waiting', 'started', 'skipped', 'missed')),
  reason TEXT NOT NULL,
  detail TEXT NOT NULL,
  operation_id UUID REFERENCES om_operations (id),
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  CONSTRAINT om_backup_schedule_runs_due UNIQUE (cluster_id, rule_id, due_at),
  CONSTRAINT om_backup_schedule_runs_operation_ck CHECK (state <> 'started' OR operation_id IS NOT NULL)
)`,
		`CREATE INDEX om_backup_schedule_runs_listed ON om_backup_schedule_runs (cluster_id, due_at DESC)`,
		`CREATE INDEX om_backup_schedule_runs_waiting ON om_backup_schedule_runs (due_at) WHERE state = 'waiting'`,
		`CREATE INDEX om_backup_schedule_runs_old ON om_backup_schedule_runs (due_at)`,
		`ALTER TABLE om_backups ADD COLUMN rule_id UUID REFERENCES om_backup_policy_rules (id), DROP CONSTRAINT om_backups_origin_check,
  ADD CONSTRAINT om_backups_origin_check CHECK (origin IN ('on_demand', 'scheduled', 'found'))`,
	},
	{
		// Operations for MongoDB: the backups a rule would delete as soon as it applies, which a person confirms first.
		`ALTER TABLE om_backup_schedules ADD COLUMN judged_at TIMESTAMPTZ`,
		`ALTER TABLE om_backups ADD COLUMN cleanup_unconfirmed BOOLEAN NOT NULL DEFAULT false`,
		`ALTER TABLE om_backups ALTER COLUMN cleanup_unconfirmed DROP DEFAULT`,
		`CREATE TABLE om_backup_cleanup_stops (
  cluster_id UUID PRIMARY KEY REFERENCES om_clusters (id),
  detail TEXT NOT NULL,
  since TIMESTAMPTZ NOT NULL
)`,
	},
	{
		// Operations for MongoDB: the clusters whose scheduled backups a restore put on hold, and whether they go on after it.
		`CREATE TABLE om_backup_holds (
  cluster_id UUID PRIMARY KEY REFERENCES om_clusters (id),
  operation_id UUID NOT NULL REFERENCES om_operations (id),
  since TIMESTAMPTZ NOT NULL
)`,
		`ALTER TABLE om_restores ADD COLUMN resume_schedules BOOLEAN NOT NULL DEFAULT false`,
		`ALTER TABLE om_restores ALTER COLUMN resume_schedules DROP DEFAULT`,
	},
	{
		// Operations for MongoDB: the storage keys an admin replaced at the storage provider while hosts may still hold them.
		`CREATE TABLE om_storage_key_answers (
  key_ref UUID PRIMARY KEY,
  answered_by TEXT NOT NULL,
  answered_at TIMESTAMPTZ NOT NULL
)`,
	},
	{
		// Operations for MongoDB: the encrypted access key ids of storage keys on hosts, to find one key typed more than once, and
		// whether an admin replaced a key's secret alone.
		`CREATE TABLE om_storage_key_ids (
  key_ref UUID PRIMARY KEY,
  access_key_id TEXT NOT NULL,
  endpoint TEXT
)`,
		`ALTER TABLE om_storage_key_answers ADD COLUMN secret_changed BOOLEAN NOT NULL DEFAULT false`,
		`ALTER TABLE om_storage_key_answers ALTER COLUMN secret_changed DROP DEFAULT`,
	},
}

// ^^^ Avoid default values in schema definition. ^^^
// Go's zero values and non-zero default values in database don't play nicely together in INSERTs and UPDATEs.

// OpenDB returns configured connection pool for PostgreSQL.
// OpenDB just validates its arguments without creating a connection to the database.
func OpenDB(params SetupDBParams) (*sql.DB, error) {
	q := make(url.Values)
	if params.SSLMode == "" {
		params.SSLMode = DisableSSLMode
	}

	q.Set("sslmode", params.SSLMode)
	if params.SSLMode != DisableSSLMode {
		q.Set("sslrootcert", params.SSLCAPath)
		q.Set("sslcert", params.SSLCertPath)
		q.Set("sslkey", params.SSLKeyPath)
	}

	uri := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(params.Username, params.Password),
		Host:     params.Address,
		Path:     params.Name,
		RawQuery: q.Encode(),
	}
	if uri.Path == "" {
		uri.Path = "postgres"
	}
	dsn := uri.String()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to create a connection pool to PostgreSQL: %w", err)
	}

	// Recycle connections so that, after a PostgreSQL failover in HA, a pool left
	// on the demoted primary (now a read-only replica) moves to the new primary.
	db.SetConnMaxLifetime(5 * time.Minute) //nolint:mnd
	db.SetConnMaxIdleTime(5 * time.Minute) //nolint:mnd
	// Sized to give DB-bound auth/role/settings paths enough headroom during
	// a reconnect storm from a fleet of agents, while staying well within
	// Postgres max_connections (set to 2000 by PMM Server).
	db.SetMaxIdleConns(50) //nolint:mnd
	db.SetMaxOpenConns(50) //nolint:mnd

	return db, nil
}

// SetupFixturesMode defines if SetupDB adds initial data to the database or not.
type SetupFixturesMode int

const (
	// SetupFixtures adds initial data to the database.
	SetupFixtures SetupFixturesMode = iota
	// SkipFixtures skips adding initial data to the database. Useful for tests.
	SkipFixtures
)

// SetupDBParams represents SetupDB parameters.
type SetupDBParams struct {
	Logf             reform.Printf
	Address          string
	Name             string
	Username         string
	Password         string
	SSLMode          string
	SSLCAPath        string
	SSLKeyPath       string
	SSLCertPath      string
	HANodeID         string
	HAPeers          []string
	SetupFixtures    SetupFixturesMode
	MigrationVersion *int
}

// SetupDB checks minimal required PostgreSQL version and runs database migrations. Optionally creates database and adds initial data.
func SetupDB(ctx context.Context, sqlDB *sql.DB, params SetupDBParams) (*reform.DB, error) {
	var logger reform.Logger
	if params.Logf != nil {
		logger = reform.NewPrintfLogger(params.Logf)
	}

	db := reform.NewDB(sqlDB, postgresql.Dialect, logger)
	errCV := checkVersion(ctx, db)
	var pErr *pq.Error
	if errors.As(errCV, &pErr) && (pErr.Code == "28000" || pErr.Code == "28P01") {
		// 28000: invalid_authorization_specification (role does not exist, e.g. with trust auth)
		// 28P01: invalid_password - with password-based auth (md5/scram-sha-256), PostgreSQL returns this
		//        even when the role doesn't exist at all, to prevent user enumeration.
		// See https://www.postgresql.org/docs/current/errcodes-appendix.html
		//
		// In HA mode the external PostgreSQL must be pre-provisioned; auto-provisioning via the
		// embedded superuser password file is not available and must not be attempted.
		if params.HANodeID != "" {
			return nil, fmt.Errorf("cannot auto-provision database in HA mode: %w", errCV)
		}
		err := initWithRoot(ctx, params)
		if err != nil {
			return nil, err
		}
		errCV = checkVersion(ctx, db)
	}

	if errCV != nil {
		return nil, errCV
	}

	keyCreated, err := initDefaultCipher(ctx, sqlDB, params.HANodeID != "")
	if err != nil {
		return nil, err
	}

	err = migrateDB(ctx, db, params, keyCreated)
	if err != nil {
		return nil, err
	}
	generatedKey.set("")

	removeStaleHANodes(ctx, db, params.HANodeID, params.HAPeers)
	resetStaleConnections(ctx, db, params.HANodeID)

	return db, nil
}

// checkVersion checks minimal required PostgreSQL server version.
func checkVersion(ctx context.Context, db reform.DBTXContext) error {
	PGVersion, err := GetPostgreSQLVersion(ctx, db)
	if err != nil {
		return err
	}

	if PGVersion.Float() < minPGVersion {
		return fmt.Errorf("unsupported PMM Server PostgreSQL server version: %s. Please upgrade to version %.1f or newer", PGVersion, minPGVersion)
	}
	return nil
}

// initWithRoot tries to create the user and the database.
func initWithRoot(ctx context.Context, params SetupDBParams) error {
	if params.Logf != nil {
		params.Logf("Creating database %s and role %s", params.Name, params.Username)
	}

	// Read postgres password from the secure file
	passwordFile := "/srv/.postgres_password" //nolint:gosec
	passwordBytes, err := os.ReadFile(passwordFile)
	if err != nil {
		return fmt.Errorf("failed to read postgres password from %s: %w", passwordFile, err)
	}

	// we use postgres user for creating database
	db, err := OpenDB(SetupDBParams{Address: params.Address, Username: "postgres", Password: string(passwordBytes)})
	if err != nil {
		return fmt.Errorf("failed to open the database: %w", err)
	}
	defer db.Close() //nolint:errcheck

	var roleCount int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_roles WHERE rolname=$1`, params.Username).Scan(&roleCount)
	if err != nil {
		return fmt.Errorf("failed to select records from the database: %w", err)
	}

	// CREATE USER, ALTER USER and CREATE DATABASE accept no bind parameters, so the name and
	// the password are quoted instead. Interpolating them raw lets either one close its quote
	// and append further statements, which run as the postgres superuser.
	quotedUser := pq.QuoteIdentifier(params.Username)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start a transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	// The statements below carry the password, which pg_stat_statements must not record.
	_, err = tx.ExecContext(ctx, `SET LOCAL pg_stat_statements.track_utility = off`)
	if err != nil {
		return fmt.Errorf("failed to stop pg_stat_statements from tracking the password: %w", err)
	}

	if roleCount == 0 {
		_, err = tx.ExecContext(ctx, fmt.Sprintf(`CREATE USER %s LOGIN PASSWORD %s`, quotedUser, pq.QuoteLiteral(params.Password)))
		if err != nil {
			return fmt.Errorf("failed to create user %s: %w", params.Username, err)
		}
	} else {
		// Role exists but authentication failed (e.g. pg_hba.conf switched from trust to
		// scram-sha-256 during an upgrade, leaving the role with no usable password hash).
		// initWithRoot is only ever called after a 28000/28P01 auth error, so resetting the
		// password to the currently configured value is OK.
		_, err = tx.ExecContext(ctx, fmt.Sprintf(`ALTER USER %s WITH PASSWORD %s`, quotedUser, pq.QuoteLiteral(params.Password)))
		if err != nil {
			return fmt.Errorf("failed to update password for user %s: %w", params.Username, err)
		}
	}

	err = tx.Commit()
	if err != nil {
		return fmt.Errorf("failed to commit user %s: %w", params.Username, err)
	}

	var dbCount int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_database WHERE datname = $1`, params.Name).Scan(&dbCount)
	if err != nil {
		return fmt.Errorf("failed to select records from the database: %w", err)
	}

	if dbCount == 0 {
		// The role owns the database: since PostgreSQL 15 the public schema belongs to
		// pg_database_owner, so ownership is what lets the role create tables in it.
		_, err = db.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %s OWNER %s`, pq.QuoteIdentifier(params.Name), quotedUser))
		if err != nil {
			return fmt.Errorf("failed to create database %s: %w", params.Name, err)
		}
	}

	return nil
}

// migrationLockID is the PostgreSQL advisory lock key held by the transaction
// running schema and data migrations ("PMME").
const migrationLockID = 0x504d4d45

// advisorSchedulesVersion is the schema version that adds the advisor_schedules table.
const advisorSchedulesVersion = 128

// applySchemaMigrations applies the schema versions after currentVersion up to
// latestVersion.
func applySchemaMigrations(tx *reform.TX, currentVersion, latestVersion int, logf reform.Printf) error {
	for version := currentVersion + 1; version <= latestVersion; version++ {
		if logf != nil {
			logf("Migrating database to schema version %d ...", version)
		}

		queries := databaseSchema[version]
		queries = append(queries, fmt.Sprintf(`INSERT INTO schema_migrations (id) VALUES (%d)`, version))
		for _, q := range queries {
			q = strings.TrimSpace(q)
			_, err := tx.Exec(q)
			if err != nil {
				return fmt.Errorf("failed to execute statement:\n%s: %w", q, err)
			}
		}
	}

	return nil
}

// lockMigrations takes the migration lock for the transaction of q. The wait
// for a node that holds it, possibly one whose host died with its session
// still open, is logged and ends with the transaction's context.
func lockMigrations(q *reform.Querier) error {
	var locked bool
	err := q.QueryRow("SELECT pg_try_advisory_xact_lock($1)", migrationLockID).Scan(&locked)
	if err == nil && !locked {
		logrus.Infof("Waiting for another PMM Server node to finish migrating the database...")
		_, err = q.Exec("SELECT pg_advisory_xact_lock($1)", migrationLockID)
	}
	if err != nil {
		return fmt.Errorf("failed to lock database migrations: %w", err)
	}

	return nil
}

// schemaVersion returns the latest applied schema version, or 0 for an empty
// database. It must not fail inside a transaction: a failed statement aborts it.
func schemaVersion(q *reform.Querier) (int, error) {
	var exists bool
	err := q.QueryRow("SELECT to_regclass('schema_migrations') IS NOT NULL").Scan(&exists)
	if err != nil {
		return 0, fmt.Errorf("failed to read schema version: %w", err)
	}
	if !exists {
		return 0, nil
	}

	var version int
	err = q.QueryRow("SELECT COALESCE(MAX(id), 0) FROM schema_migrations").Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("failed to read schema version: %w", err)
	}

	return version, nil
}

// migrateDB runs PostgreSQL database migrations. The keyCreated argument tells
// that the encryption key was generated at this start, see migrateEncryption.
// Waiting for another node's migrations ends with ctx.
func migrateDB(ctx context.Context, db *reform.DB, params SetupDBParams, keyCreated bool) error {
	latestVersion := len(databaseSchema) - 1 // skip item 0
	if params.MigrationVersion != nil {
		latestVersion = *params.MigrationVersion
	}

	// rollback all migrations if one of them fails; PostgreSQL supports DDL transactions
	return db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		// HA nodes starting together must not run the same migrations twice:
		// serialize them and read the schema version under the lock
		err := lockMigrations(tx.Querier)
		if err != nil {
			return err
		}
		currentVersion, err := schemaVersion(tx.Querier)
		if err != nil {
			return err
		}
		if params.Logf != nil {
			params.Logf("Current database schema version: %d. Latest version: %d.", currentVersion, latestVersion)
		}

		err = applySchemaMigrations(tx, currentVersion, latestVersion, params.Logf)
		if err != nil {
			return err
		}

		err = seedDefaultAdvisorSchedule(ctx, tx.Querier, currentVersion, latestVersion)
		if err != nil {
			return err
		}

		// data migration relies on the latest schema; skip it when an older
		// schema version is explicitly requested (only done in tests)
		if latestVersion == len(databaseSchema)-1 {
			err = migrateEncryption(tx.Querier, encryptionMigrationParams(params, keyCreated))
			if err != nil {
				return err
			}
		}

		if params.SetupFixtures == SkipFixtures {
			return nil
		}

		// fill settings with defaults
		s, err := GetSettings(tx)
		if err != nil {
			return err
		}
		err = SaveSettings(tx, s)
		if err != nil {
			return err
		}

		if params.HANodeID != "" {
			err = setupPMMServerHAAgents(tx.Querier, params)
		} else {
			err = setupPMMServerAgents(tx.Querier, params)
		}
		if err != nil {
			return err
		}

		return nil
	})
}

// encryptionMigrationParams returns the migrateEncryption parameters for a migrateDB run.
func encryptionMigrationParams(params SetupDBParams, keyCreated bool) migrationParams {
	mp := migrationParams{keyCreated: keyCreated, ha: params.HANodeID != ""}
	if params.SetupFixtures != SkipFixtures && !mp.ha {
		// the database setupPMMServerAgents connects PMM Server's own Agents to
		mp.pmmServerDB = &params
	}

	return mp
}

// seedDefaultAdvisorSchedule creates the default schedule in the migration run that adds its table,
// from DefaultAdvisorSchedule, so changing the default needs no migration. The schedule is written
// with the current model, so only a run to the latest schema version creates it.
func seedDefaultAdvisorSchedule(ctx context.Context, q *reform.Querier, currentVersion, latestVersion int) error {
	if currentVersion >= advisorSchedulesVersion || latestVersion != len(databaseSchema)-1 {
		return nil
	}

	s := DefaultAdvisorSchedule()
	err := normalizeAdvisorSchedule(s)
	if err != nil {
		return err
	}
	// not uuid.NewString: tests make that source deterministic, and migrating must not shift their IDs
	id, err := uuid.NewRandomFromReader(rand.Reader)
	if err != nil {
		return err
	}
	s.ID = id.String()
	return q.WithContext(ctx).Insert(s)
}

// removeStaleHANodes drops the Inventory Nodes of HA replicas that were scaled away. Those rows are
// cosmetic, so failures are only logged and never returned: tidying them up must not take a replica
// with it.
//
// It runs at startup on every replica, deliberately not on the elected leader. PMM_HA_PEERS is
// fixed into a process's environment when the pod starts and cannot be re-read, so only at startup
// is it guaranteed to describe the current cluster - the pod was just created from the current
// StatefulSet template. Leadership can be acquired much later: a rolling update recreates the
// leader, forcing an election that a not-yet-updated pod can win, and that pod would then sweep
// with a peer list older than the cluster. On a scale-up that deletes the new replica's Node and
// Agents, which was reproduced on a 2 -> 3 scale-up. It also has to work without a leader at all,
// since a replica scaled down to one cannot reach quorum.
//
// Replicas racing each other is harmless: each Node is removed in a transaction of its own, and one
// that another replica already took is tolerated.
//
// The localHANodeID argument is the calling replica's own PMM_HA_NODE_ID; see FindStaleHANodes.
func removeStaleHANodes(ctx context.Context, db *reform.DB, localHANodeID string, haPeers []string) {
	if localHANodeID == "" {
		return
	}

	l := logrus.WithFields(logrus.Fields{"component": "ha", "ha_node_id": localHANodeID})

	nodes, err := FindStaleHANodes(db.WithContext(ctx), localHANodeID, haPeers)
	if err != nil {
		l.WithError(err).Warn("Failed to look for stale HA nodes.")
		return
	}

	for _, node := range nodes {
		nodeL := l.WithFields(logrus.Fields{"node_id": node.NodeID, "node_name": node.NodeName})

		// A transaction per Node: a failure rolls that Node back whole instead of leaving it
		// half-removed, and leaves the Nodes this sweep hasn't reached yet alone.
		err := db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			return RemoveStaleHANode(tx.Querier, node.NodeID)
		})
		switch {
		case err == nil:
			nodeL.Info("Removed stale HA node, it is not a part of the cluster anymore.")
		case errors.Is(err, reform.ErrNoRows), status.Code(err) == codes.NotFound:
			nodeL.WithError(err).Info("Stale HA node was already removed by another replica.")
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			nodeL.WithError(err).Info("Startup was cancelled, stopping the removal of stale HA nodes.")
			return
		default:
			nodeL.WithError(err).Warn("Failed to remove a stale HA node, keeping it.")
		}
	}
}

// resetStaleConnections persists as disconnected the pmm-agent connections of this replica, see
// ResetHANodeConnections. It runs at startup, before any connection is served and before the
// replica joins the cluster.
func resetStaleConnections(ctx context.Context, db *reform.DB, localHANodeID string) {
	if localHANodeID == "" {
		return
	}

	l := logrus.WithFields(logrus.Fields{"component": "ha", "ha_node_id": localHANodeID})

	reset, err := ResetHANodeConnections(db.WithContext(ctx), localHANodeID)
	if err != nil {
		l.WithError(err).Warn("Failed to reset stale agent connections.")
		return
	}
	if reset > 0 {
		l.WithField("count", reset).Info("Reset stale agent connections.")
	}
}

type agentConfig struct {
	ID string `yaml:"id"`
}

func setupPMMServerHAAgents(q *reform.Querier, params SetupDBParams) error {
	agentID := uuid.New().String()
	nodeID := uuid.New().String()

	// create PMM Server Node and associated Agents in HA mode
	logrus.Infof("Setting up PMM Server agents in HA mode, Node ID: %s", params.HANodeID)

	file, err := os.Open(AgentConfigFilePath)
	if err != nil {
		return err
	}
	defer func() {
		_ = file.Close()
	}()

	var agentConfig agentConfig
	err = yaml.NewDecoder(file).Decode(&agentConfig)
	if err != nil {
		return fmt.Errorf("could not parse agent config file %s: %w", AgentConfigFilePath, err)
	}

	if agentConfig.ID == "" {
		return fmt.Errorf("the agent ID is empty in config file %s", AgentConfigFilePath)
	}

	if agentConfig.ID != PMMServerAgentID {
		// check if the agent with such ID already exists
		agent, err := FindAgentByID(q, agentConfig.ID)
		if err == nil {
			logrus.Infof("PMM Agent with ID %s already exists, skipping creation", agentConfig.ID)
			PMMServerAgentID = agentConfig.ID
			PMMServerNodeID = pointer.Get(agent.RunsOnNodeID)
			return nil
		}
	}

	args := []string{
		"setup",
		"--config-file", AgentConfigFilePath,
		"--server-address", "127.0.0.1:8443",
		"--id", agentID,
		"--skip-registration",
		"--server-insecure-tls",
	}
	cmd := exec.Command("pmm-agent", args...) //nolint:gosec
	logrus.Debugf("Running: pmm-agent %s", strings.Join(cmd.Args, " "))
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("error setting up pmm-agent: %w: %s", err, output)
	}

	labels := map[string]string{
		"cluster":     "pmm",
		"environment": "pmm",
	}

	node, err := createNodeWithID(q, nodeID, ContainerNodeType, &CreateNodeParams{
		NodeName:        params.HANodeID,
		Address:         LocalhostAddr,
		CustomLabels:    labels,
		IsPMMServerNode: true,
	})
	if err != nil {
		logrus.Errorf("Failed to create a node with ID %s: %s", nodeID, err)
		return err
	}

	agent, err := createPMMAgentWithID(q, agentID, node.NodeID, labels)
	if err != nil {
		return err
	}

	_, err = CreateNodeExporter(q, agent.AgentID, labels, false, false, []string{}, nil, "")
	if err != nil {
		return err
	}

	// set PMMServerAgentID and PMMServerNodeID to generated values in HA setup
	PMMServerAgentID = agent.AgentID
	logrus.Infof("Set PMMServerAgentID to: %s", PMMServerAgentID)
	PMMServerNodeID = node.NodeID
	logrus.Infof("Set PMMServerNodeID to: %s", PMMServerNodeID)

	return nil
}

func setupPMMServerAgents(q *reform.Querier, params SetupDBParams) error {
	// create PMM Server Node and associated Agents
	node, err := createNodeWithID(q, PMMServerNodeID, ContainerNodeType, &CreateNodeParams{
		NodeName:        "pmm-server",
		Address:         LocalhostAddr,
		IsPMMServerNode: true,
	})
	if err != nil {
		if status.Code(err) == codes.AlreadyExists {
			// this fixture was already added previously
			return nil
		}
		return err
	}

	_, err = createPMMAgentWithID(q, PMMServerAgentID, node.NodeID, nil)
	if err != nil {
		return err
	}
	_, err = CreateNodeExporter(q, PMMServerAgentID, nil, false, false, []string{}, nil, "")
	if err != nil {
		return err
	}

	address, port, err := parsePGAddress(params.Address)
	if err != nil {
		return err
	}
	if params.Address != DefaultPostgreSQLAddr {
		node, err = CreateNode(q, RemoteNodeType, &CreateNodeParams{
			NodeName: PMMServerPostgreSQLNodeName,
			Address:  address,
		})
		if err != nil {
			return err
		}
	} else {
		// Using postgres database in order to get metrics from entrypoint extension setup for QAN.
		params.Name = ""
	}

	// create PostgreSQL Service and associated Agents
	service, err := AddNewService(q, PostgreSQLServiceType, &AddDBMSServiceParams{
		ServiceName: PMMServerPostgreSQLServiceName,
		NodeID:      node.NodeID,
		Database:    params.Name,
		Address:     &node.Address,
		Port:        &port,
	})
	if err != nil {
		return err
	}

	ap := &CreateAgentParams{
		PMMAgentID:    PMMServerAgentID,
		ServiceID:     service.ServiceID,
		TLS:           params.SSLMode != DisableSSLMode,
		TLSSkipVerify: params.SSLMode == DisableSSLMode || params.SSLMode == VerifyCaSSLMode,
		Username:      params.Username,
		Password:      params.Password,
		QANOptions: QANOptions{
			CommentsParsingDisabled: true,
		},
	}
	ap.PostgreSQLOptions, err = pmmServerPostgreSQLOptions(params)
	if err != nil {
		return err
	}
	_, err = CreateAgent(q, PostgresExporterType, ap)
	if err != nil {
		return err
	}

	// PMM-6659: QAN's PgStatMonitorAgent agent running on PMM Server is disabled by default.
	// It can be enabled by setting PMM_ENABLE_INTERNAL_PG_QAN=1
	// We rely on just the environment variable here since we run this set up before loading the server settings.
	ap.Disabled = !env.GetBool(env.EnableInternalPgQAN)
	_, err = CreateAgent(q, QANPostgreSQLPgStatementsAgentType, ap)
	if err != nil {
		return err
	}

	return nil
}

// pmmServerPostgreSQLOptions returns the TLS files PMM Server connects to its
// database with, for the Agents of its own PostgreSQL Service.
func pmmServerPostgreSQLOptions(params SetupDBParams) (PostgreSQLOptions, error) {
	var options PostgreSQLOptions
	if params.SSLMode == DisableSSLMode {
		return options, nil
	}
	for path, field := range map[string]*string{
		params.SSLCAPath:   &options.SSLCa,
		params.SSLCertPath: &options.SSLCert,
		params.SSLKeyPath:  &options.SSLKey,
	} {
		if path == "" {
			continue
		}
		content, err := os.ReadFile(path) //nolint:gosec
		if err != nil {
			return PostgreSQLOptions{}, err
		}
		*field = string(content)
	}

	return options, nil
}

// parsePGAddress parses PostgreSQL address into address:port; if no port specified returns default port number.
func parsePGAddress(address string) (string, uint16, error) {
	if !strings.Contains(address, ":") {
		return address, 5432, nil //nolint:mnd
	}
	address, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return "", 0, err
	}
	parsedPort, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return "", 0, err
	}
	return address, uint16(parsedPort), nil
}
