> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Connect Azure instance to PMM

Technical Preview

Microsoft Azure functionality is currently in [technical preview](https://docs.percona.com/percona-monitoring-and-management/3/reference/glossary.md#technical-preview) and is subject to change.

## Activate Microsoft Azure

The Microsoft Azure feature is turned off by default. To turn it on:

1. Go to **Configuration > Settings > Advanced Settings**.
1. Click the toggle in the **Technical preview features** section of the page.

## Prerequisites

PMM can monitor [Azure](https://azure.microsoft.com) database instances similar to other remote instances. In this case, the PMM Client is not installed on the host where the database server is deployed.

By using the PMM web interface, you connect to the Azure DB instance. Discovery is not yet implemented in PMM but it is possible to add known instances by providing the connection parameters.

1. Minimize network latency between PMM Server and the Azure instance.
1. Configure firewall rules to allow PMM Server access to your Azure database:

*Image: !image*

## Setting up a MySQL instance

Query Analytics requires you to configure *Performance Schema* as the query source, because the slow query log is stored on the Azure side, and QAN agent is not able to read it. Enable the `performance_schema` option under `Parameter Groups` in Azure MySQL databases.

When adding a monitoring instance for Azure, specify a unique name to distinguish it from the local MySQL instance. If you do not specify a name, it will use the client’s host name.

Create the `pmm` user with the following privileges on the Azure MySQL database instance that you want to monitor:

```sql
CREATE USER 'pmm'@'%' IDENTIFIED BY 'pass';
GRANT SELECT, PROCESS, REPLICATION CLIENT ON *.* TO 'pmm'@'%';
ALTER USER 'pmm'@'%' WITH MAX_USER_CONNECTIONS 10;
```

## Adding an Azure instance

Follow the instructions for remotes instances explained [here](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/aws.md), Azure MySQL databases are similar to AWS RDS databases.

Example:

*Image: !image*

and be sure to set *Performance Schema* as the query collection method for Query Analytics.

*Image: !image*

### MariaDB

MariaDB up to version 10.2 works out of the box but starting with MariaDB 10.3 instrumentation is disabled by default and cannot be enabled since there is no SUPER role in Azure-MariaDB. So, it is not possible to run the required queries to enable instrumentation. Monitoring will work but Query Analytics won’t receive any query data.

### PostgreSQL

For PostgreSQL follow the same methods used for MySQL and MariaDB and enable `track_io_timing` in the instance configuration to enable Query Analytics.

*Image: !image*

For Query Analytics, set the server parameter:

```ini
pg_stat_statements.track = all
```

## To discover databases on Azure

You need to get the Client ID, Client Secret, Tenant ID and Subscription ID.

### Get the subscription ID

To get a subscription ID:

1. Search **Subscriptions**, click on your subscription name *Image: !*
1. Copy the subscription ID

*Image: !*

### Create a new application to get the tenant ID, client ID and the client secret

To get the tenant ID, client ID and the client secret:

1. Search for **Azure Active Directory** *Image: !*

1. Register a new application *Image: !* *Image: !* *Image: !*

1. At this point you can copy the client and tenant IDs. *Image: !*

1. Create an application secret. *Image: !* *Image: !* *Image: !*

1. Copy the **value** of the application secret. Once you leave this page you won’t be able to see the secret again and you will have to generate a new one. *Image: !*

1. Give API access permissions to your application.

   - Search for **Subscriptions** like in step 1.
   - Select your application and grant **Monitor Reader** permissions. This might require you to have admin permissions in your Azure account.

*Image: !* *Image: !* *Image: !* *Image: !*

When you fill in all fields press the **Discover** button and you will see a list of available databases for monitoring.

*Image: !*

You can monitor 6 types of databases:

- `Microsoft.DBforMySQL/servers`
- `Microsoft.DBforMySQL/flexibleServers`
- `Microsoft.DBforMariaDB/servers`
- `Microsoft.DBforPostgreSQL/servers`
- `Microsoft.DBforPostgreSQL/flexibleServers`
- `Microsoft.DBforPostgreSQL/serversv2`

You can find more details on how to create DB on Azure at:

- <https://docs.microsoft.com/en-us/azure/postgresql/>
- <https://docs.microsoft.com/en-us/azure/mysql/>

Tip

You must set `pg_stat_statements.track = all` in your PostgreSQL Server settings to use PMM Query Analytics. [Read more](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md#configure-monitoring-extension).

*Image: !*

In the list of databases on the **Discovery** page click **Start Monitoring** to add the selected Azure Database to PMM.

Fill in all required fields. To set how long PMM waits when connecting, enter a value in **Connection timeout**. Leave it empty to use the default of 5s. Click **Add service**.

PMM can use 3 exporters to collect metrics:

- Azure Metrics Exporter – collect “system” metrics related to DB.

  - `node_cpu_average`
  - `azure_resource_info`
  - `node_filesystem_size_bytes`
  - `azure_memory_percent_average`
  - `azure_storage_percent_average`
  - `azure_storage_used_bytes_average`
  - `node_network_receive_bytes_total`
  - `node_network_transmit_bytes_total`

- `mysql_exporter` or `postgres_exporter` – to collect database related metrics.

- pmm-agent to collect queries related metrics using [`pg_stat_statements`](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md#configure-monitoring-extension) for PostgreSQL or Performance Schema for MySQL (MariaDB)

### Adding an Azure instance on PMM Client side

TLS/SSL is enforced on Azure MySQL servers by default. Download the CA certificate from the **Networking** tab of your Azure database instance. The certificate is typically named `DigiCertGlobalRootCA.crt.pem`.

Partial certificate support

Azure MySQL Flexible Server requires only the CA certificate for TLS connections. Client certificates are optional and only needed if you’ve configured client certificate authentication on your Azure database.

**Without TLS/SSL (if disabled on server side)**

Use this option only if you’ve explicitly disabled TLS/SSL on your Azure MySQL server:

```bash
pmm-admin add mysql \
  --username=azureuser \
  --password=secure \
  --host=azuremysql.mysql.database.azure.com \
  --service-name=azure1 \
  --query-source=perfschema
```

**With TLS/SSL using CA certificate only (recommended for Azure)**

This is the recommended approach for most Azure MySQL instances. Provide only the CA certificate to establish encrypted connections:

```bash
pmm-admin add mysql \
  --username=azureuser \
  --password=secure \
  --host=azuremysql.mysql.database.azure.com \
  --service-name=azure1 \
  --query-source=perfschema \
  --tls \
  --tls-ca=DigiCertGlobalRootCA.crt.pem
```

**With TLS/SSL and client authentication (if required by your Azure configuration)**

Use this option only if you’ve configured client certificate authentication on your Azure database:

```bash
pmm-admin add mysql \
  --username=azureuser \
  --password=secure \
  --host=azuremysql.mysql.database.azure.com \
  --service-name=azure1 \
  --query-source=perfschema \
  --tls \
  --tls-ca=DigiCertGlobalRootCA.crt.pem \
  --tls-cert=client-cert.pem \
  --tls-key=client-key.pem
```

#### Certificate file location

When using TLS certificates with Azure MySQL, make sure to:

- store the downloaded `DigiCertGlobalRootCA.crt.pem` file on the server where PMM Client is installed
- provide the full path to the certificate in the `--tls-ca` parameter
- use `--tls-skip-verify` only in development/testing environments to skip hostname validation
