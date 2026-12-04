> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Get started with PMM

To get up and running with Percona Monitoring and Management (PMM) in no time, install PMM on Bare Metal using the Easy-install script for Docker.

This is the simplest and most efficient way to install PMM with Docker.

Alternative installation options

For alternative setups or if you’re not using Docker, explore the additional installation options detailed in the **Setting up** chapter:

- [Deploy on Podman](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/index.md)
- [Deploy based on a Docker image](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/index.md)
- [Deploy on Kubernetes/OpenShift via Helm](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/index.md)
- [Run a PMM instance hosted at AWS Marketplace](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/aws/deploy_aws.md)

#### Prerequisites

Before you start installing PMM, verify that your system meets the compatibility requirements:

Verify system compatibility

- System: Linux-compatible system with `sudo` privileges or `root` access
- Network: Internet connectivity to download PMM components
- Ports: Your system’s firewall should allow TCP traffic on port `443`

## Install PMM

The Easy-install script only runs on Linux-compatible systems. To use it, run the command with `sudo` privileges or as `root`:

1. Download and install PMM using `cURL` or `wget`:

   **cURL**

   ```sh
   curl -fsSL https://raw.githubusercontent.com/percona/pmm/refs/heads/main/get-pmm.sh | /bin/bash
   ```

   **wget**

   ```sh
   wget -qO - https://raw.githubusercontent.com/percona/pmm/refs/heads/main/get-pmm.sh | /bin/bash
   ```

1. After the installation is complete, log into PMM with the default `admin:admin` credentials.

What’s happening under the hood?

This script does the following:

- Installs Docker if it is not installed on your system.
- Stops and renames any currently running PMM Docker container from `pmm-server` to `pmm-server-{timestamp}`. This old `pmm-server` container is not a recoverable backup.
- Pulls and runs the latest PMM Docker image.

## Connect database

Once PMM is set up, choose the database or the application that you want it to monitor:

**MySQL**

To connect a self-hosted MySQL database:

1. Create database account for PMM using the following command example. This creates a database user with name `pmm`, password `<your_password>`, and the necessary permissions:

   ```sql
   CREATE USER 'pmm'@'127.0.0.1' IDENTIFIED BY '<your_password>' WITH MAX_USER_CONNECTIONS 10;
   GRANT SELECT, PROCESS, REPLICATION CLIENT, RELOAD, BACKUP_ADMIN ON *.* TO 'pmm'@'127.0.0.1';
   ```

1. To optimize server-side resources, install PMM Client via Package Manager on the database node:

   **Debian-based**

   Install the following with `root` permission:

   1. Install the [Percona Release Tool](https://docs.percona.com/percona-software-repositories/installing.html). If this is already, make sure to update it to the latest version:

      ```sh
      wget https://repo.percona.com/apt/percona-release_latest.generic_all.deb
      dpkg -i percona-release_latest.generic_all.deb
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      apt update
      apt install -y pmm-client
      ```

   **Red Hat-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version.

      ```sh
      yum install -y https://repo.percona.com/yum/percona-release-latest.noarch.rpm
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      yum install -y pmm-client
      ```

1. Register PMM Client:

   ```sh
   pmm-admin config --server-insecure-tls --server-url=https://admin:admin@X.X.X.X:443
   ```

1. Add the MySQL database using Performance Schema:

   ```sh
   pmm-admin add mysql --query-source=perfschema --username=pmm --password=<your_password>
   ```

Alternative database connection workflows

While the default instructions above focus on connecting a self-hosted MySQL database, PMM offers the flexibility to connect to various MySQL databases, including [Azure MySQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/azure.md) or [Google Cloud MySQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/google.md).

The PMM Client installation also comes with options: in addition to the installation via Package Manager described above, you can also install it as a Docker container or as a binary package. Explore [alternative PMM Client installation options](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/index.md) for more information.

Additionally, if direct access to the database node isn’t available, opt to [Add remote instance via User Interface](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mysql/mysql.md#check-the-service) instead.

**PostgreSQL**

To connect a PostgreSQL database:

1. Create a PMM-specific user for monitoring:

   ```text
   CREATE USER pmm WITH SUPERUSER ENCRYPTED PASSWORD '<your_password>';
   ```

1. Ensure that PMM can log in locally as this user to the PostgreSQL instance. To enable this, edit the `pg_hba.conf` file. If not already enabled by an existing rule, add:

   ```text
   local   all             pmm                                md5
   # TYPE  DATABASE        USER        ADDRESS                METHOD
   ```

1. Set up the `pg_stat_monitor` database extension and configure your database server accordingly.

   If you need to use the `pg_stat_statements` extension instead, see [Adding a PostgreSQL database](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md) and the [`pg_stat_monitor` online documentation](https://docs.percona.com/pg-stat-monitor/configuration.html) for details about available parameters.

1. Set or change the value for `shared_preload_library` in your `postgresql.conf` file:

   ```ini
   shared_preload_libraries = 'pg_stat_monitor'
   ```

1. Set up configuration values in your `postgresql.conf` file:

   ```ini
   pg_stat_monitor.pgsm_query_max_len = 2048
   ```

1. In a `psql` session, run the following command to create the view where you can access the collected statistics. We recommend that you create the extension for the `postgres` database so that you can receive access to statistics from each database.

   ```text
   CREATE EXTENSION pg_stat_monitor;
   ```

1. To optimize server-side resources, install PMM Client via Package Manager on the database node:

   **Debian-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      wget https://repo.percona.com/apt/percona-release_latest.generic_all.deb
      dpkg -i percona-release_latest.generic_all.deb
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      apt update
      apt install -y pmm-client
      ```

   **Red Hat-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      yum install -y https://repo.percona.com/yum/percona-release-latest.noarch.rpm
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      yum install -y pmm-client
      ```

1. Register PMM Client:

   ```sh
   pmm-admin config --server-insecure-tls --server-url=https://admin:admin@X.X.X.X:443
   ```

1. Add the PostgreSQL database:

   ```sh
   pmm-admin add postgresql --username=pmm --password=<your_password>
   ```

For detailed instructions and advanced installation options, see [Adding a PostgreSQL database](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md).

**MongoDB**

To connect a MongoDB database:

1. Run the following command in `mongo` shell to create a role with the monitoring permissions:

   ```text
   db.createRole({
       "role": "pmmMonitor",
       "privileges":
       [
          { 
            "resource": { "db": "", "collection": "" },
            "actions": [ "collStats", "dbHash", "dbStats", "indexStats", "find", "listIndexes", "listCollections" ]
          },
          {
            "resource": { "db": "", "collection": "system.version" },
            "actions": [ "find" ]
          },
          {
            "resource": { "db": "", "collection": "system.profile" },
            "actions": [ "find", "dbStats", "collStats", "indexStats" ]
          }                  
       ],
       "roles": []
   })
   ```

1. Create a user and grant it the role created above:

   **MongoDB 8.0+**

   MongoDB 8.0 introduced stricter security for direct shard access. For MongoDB 8.0 and later, the PMM user also requires the `directShardOperations` role to collect complete metrics from all cluster components.

   ```javascript
     db.getSiblingDB("admin").createUser({
         "user": "pmm",
         "pwd": "<SECURE_PASSWORD>",  // Replace with a secure password
         "roles": [
             { "db": "admin", "role": "pmmMonitor" },
             { "db": "local", "role": "read" },
             { "db": "admin", "role": "clusterMonitor" },
             { "db": "admin", "role": "directShardOperations" }
         ]
     })
   ```

   **MongoDB \<8.0**

   ```javascript
   db.getSiblingDB("admin").createUser({
         "user": "pmm",
         "pwd": "<SECURE_PASSWORD>",  // Replace with a secure password
         "roles": [
             { "db": "admin", "role": "pmmMonitor" },
             { "db": "local", "role": "read" },
             { "db": "admin", "role": "clusterMonitor" }
         ]
     })
   ```

1. To optimize server-side resources, install PMM Client via Package Manager on the database node:

   **Debian-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      wget https://repo.percona.com/apt/percona-release_latest.generic_all.deb
      dpkg -i percona-release_latest.generic_all.deb
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      apt update
      apt install -y pmm-client
      ```

   **Red Hat-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      yum install -y https://repo.percona.com/yum/percona-release-latest.noarch.rpm
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      yum install -y pmm-client
      ```

1. Register PMM Client:

   ```sh
   pmm-admin config --server-insecure-tls --server-url=https://admin:admin@X.X.X.X:443
   ```

1. Add the MongoDB database:

   ```text
   pmm-admin add mongodb --username=pmm --password=<your_password> --cluster <your_cluster_or_replica_set_name>
   ```

For detailed instructions, see [Adding a MongoDB database for monitoring](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mongodb.md).

**Valkey/Redis**

To connect a Valkey or Redis database:

1. Set up authentication for PMM monitoring. If you’re using Valkey 6.0+ with ACL enabled, run the following command in the Valkey CLI to create a dedicated monitoring user with read-only permissions. For Redis or Valkey instances without ACL, use the password-based authentication method instead:

   ```text
   ACL SETUSER pmm on ><your_password> ~* +@read +info +config|get +slowlog +latency
   ```

1. Install PMM Client on the database node via Package Manager:

   **Debian-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      wget https://repo.percona.com/apt/percona-release_latest.generic_all.deb
      dpkg -i percona-release_latest.generic_all.deb
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      apt update
      apt install -y pmm-client
      ```

   **Red Hat-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
          yum install -y https://repo.percona.com/yum/percona-release-latest.noarch.rpm
      ```

   1. Enable the PMM client repository:

      ```sh
          percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
          yum install -y pmm-client
      ```

1. Register PMM Client:

   ```sh
   pmm-admin config --server-insecure-tls --server-url=https://admin:admin@X.X.X.X:443
   ```

1. Add the Valkey or Redis database:

   ```sh
   pmm-admin add valkey \
     Valkey-Primary \
     localhost:6379 \
     --username=pmm \
     --password=<your_password> \
     --environment=production
   ```

For detailed setup instructions, remote monitoring, TLS and advanced options, see [Connecting Valkey/Redis databases to PMM](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/valkey-redis.md).

**ProxySQL**

To connect a ProxySQL service:

1. Configure a read-only account for monitoring using the [`admin-stats_credentials`](https://proxysql.com/documentation/global-variables/admin-variables/#admin-stats_credentials) variable in ProxySQL.

1. To optimize server-side resources, install PMM Client via Package Manager on the database node:

   **Debian-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      wget https://repo.percona.com/apt/percona-release_latest.generic_all.deb
      dpkg -i percona-release_latest.generic_all.deb
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      apt update
      apt install -y pmm-client
      ```

   **Red Hat-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      yum install -y https://repo.percona.com/yum/percona-release-latest.noarch.rpm
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      yum install -y pmm-client
      ```

1. Register PMM Client:

   ```sh
   pmm-admin config --server-insecure-tls --server-url=https://admin:admin@X.X.X.X:443
   ```

1. Add the ProxySQL service:

   ```text
   pmm-admin add proxysql --username=pmm --password=<your_password>
   ```

For detailed instructions, see [Enable ProxySQL performance metrics monitoring](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/proxysql.md).

**HAProxy**

To connect an HAProxy service:

1. [Set up an HAproxy instance](https://www.haproxy.com/blog/haproxy-exposes-a-prometheus-metrics-endpoint).

1. Add the instance to PMM (default address is <http://localhost:8404/metrics>), and use the `haproxy` alias to enable HAProxy metrics monitoring.

1. To optimize server-side resources, install PMM Client via Package Manager on the database node:

   **Debian-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      wget https://repo.percona.com/apt/percona-release_latest.generic_all.deb
      dpkg -i percona-release_latest.generic_all.deb
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      apt update
      apt install -y pmm-client
      ```

   **Red Hat-based**

   Install the following with `root` permission:

   1. Install [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) tool. If this is already installed, [update percona-release](https://docs.percona.com/percona-software-repositories/updating.html) to the latest version:

      ```sh
      yum install -y https://repo.percona.com/yum/percona-release-latest.noarch.rpm
      ```

   1. Enable the PMM client repository:

      ```sh
      percona-release enable pmm3-client release
      ```

   1. Install the PMM Client package:

      ```sh
      yum install -y pmm-client
      ```

1. Register PMM Client:

   ```sh
   pmm-admin config --server-insecure-tls --server-url=https://admin:admin@X.X.X.X:443
   ```

1. Run the command below, specifying the \`listen-port\`\` as the port number where HAProxy is running. (This flag is mandatory.)

   ```sh
   pmm-admin add haproxy --listen-port=8404
   ```

For detailed instructions and more information on the command arguments, see the [HAProxy topic](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/haproxy.md).

## Check database monitoring results

After installing PMM and connecting the database, go to the database’s Instance Summary dashboard. This shows essential information about your database performance and an overview of your environment.

For more information, see [PMM Dashboards](https://docs.percona.com/percona-monitoring-and-management/3/use/dashboards-panels/index.md).

## Next steps

- [Configure PMM via the interface](https://docs.percona.com/percona-monitoring-and-management/3/configure-pmm/configure.md)
- [Manage users in PMM](https://docs.percona.com/percona-monitoring-and-management/3/admin/manage-users/index.md)
- [Set up roles and permissions](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/index.md)
- [Back up and restore data in PMM](https://docs.percona.com/percona-monitoring-and-management/3/backup/index.md)
