# Data handling in PMM

The following questions are being answered related to personal and confidential data handling in PMM:
{.power-number}

1. Which type of data is transmitted?

      |**Data collection source**                                       | **Data collected** |
      | --------------------------------------------------------------- | ------------------------------------------------------
      | DB host to PMM                                                  | Database performance metrics <br/> SQL query examples for query analytics (optional - can be disabled via UI checkbox or CLI flag).
      | PMM to DB Host                                                  | DSN and credentials for database access. A separate DB user is used (limited access) to retrieve metrics from the database.
      | DB Host to S3 compatible storage location                       | Database backup - optional if PMM Administrator configures it with Public Cloud (AWS, GCP, etc) as a possible storage location.
      | PMM Server to Percona Cloud                                     | Telemetry data is collected. </br/> PMM Server collects varying amounts of data from version to version, and no personal or confidential information is collected. See [Telemetry](../configure-pmm/advanced_settings.md#telemetry) for details on the data being transmitted.
      | PMM Server to the model provider of [PMM Assistant](../use/pmm-assistant.md) | Optional and off by default. If a PMM administrator turns on PMM Assistant and connects a model, PMM Server sends the users' questions and the PMM data needed to answer them. This can include query texts with literal values, execution plans, table definitions, metrics, alerts, Advisor results, server configuration, and names of services, nodes, databases, users and client hosts. The administrator chooses the provider, which can be a server of your own. See [Data sent to the model provider](../use/pmm-assistant.md#data-sent-to-the-model-provider).


2. Where is the data obtained from the DB host transmitted?

    All data gathered from the DB Host is transmitted to the PMM Server. It is possible to transmit DB backups to Cloud S3 storage (optional). 

    Telemetry data is sent to Percona Cloud. This does not contain any sensitive or personally identifiable information.

    If a PMM administrator turns on PMM Assistant, PMM Server also sends the data that an answer needs to the model provider that the administrator chose (optional).

3. What is the purpose and nature of data processing?

    As described in our [Privacy Policy](https://www.percona.com/privacy-policy), data is collected to provide Percona services and improve our products.

    PMM does not explicitly collect or transfer personal data. However, if Query Analytics (QAN) is enabled and query example collection is not disabled, SQL query examples with actual data values may be gathered. This means personal data could appear in query text if it exists within your database.

    To prevent query example collection:

    - From the UI: select the **Disable query examples** checkbox in the **Additional options** section when adding a MySQL or PostgreSQL service.

    - From the command line: use the `--disable-queryexamples` flag when adding MySQL or PostgreSQL (with pgstatmonitor) services via CLI.

    QAN data remains within the PMM Server, unless a PMM administrator turns on [PMM Assistant](../use/pmm-assistant.md). The assistant then sends the QAN data that an answer needs, which can include query examples, to the model provider that the administrator chose.

    PMM Server stores what users keep of the assistant in its internal database, unencrypted. This data can hold query texts and metrics:

    - Chats, until 90 days after their last message or until the user deletes them.
    - Pages, with their texts and the queries of their charts, until 90 days after their last change, or until the user deletes them. PMM keeps a page that is pinned or has a link, and for 90 days after its last pin or link is removed.
    - Links to pages, each with a copy of the page, until the author or a PMM administrator deletes them.
    - Pins, which hold the queries of a chart but not its data, until the user removes them.
    - Saved investigations, with the data that they show, until their author or, for shared ones, a PMM administrator deletes them.

    PMM Server also counts the requests and tokens that each user of the assistant takes per day and model. It stores these numbers with the user's login name for 90 days. PMM administrators can read them.

4. What is the frequency and volume of processed data?

    By default, metrics data is gathered every 5, 10 or 60 minutes. In case Query Analytics is enabled and SQL query examples are gathered every minute, we don't use any special processing for personal or confidential data. PMM Server has no clue about the meaning of the data inside the SQL query.
    
    So it is processed as usual, which is to store inside the PMM Server and present on the PMM UI by request.

    Other than email addresses for Grafana users, PMM does not directly ask or collect any other personal data. For more information about the telemetry data that is collected, please refer to the [Percona Privacy Policy](http://www.percona.com/privacy-policy/). 

5. What applications or third parties can access the data created and processed by the cloud service?

    Third parties or other applications are not able to access the data gathered by the PMM Server, except for the data that you choose to send out: database backups in S3 compatible storage, and the data that PMM Assistant sends to its model provider. Both are optional and off by default. AI clients that you connect to the [MCP endpoint](../api/mcp.md), which is off by default too, read PMM data with the credentials that you give them.

6. Is Personal Data processed for other applications or parties, and should the data that is processed in the cloud service be available to other applications or 3rd parties?

    PMM Server doesn't pass any gathered, personal or confidential data to Percona Cloud. It passes such data to a third party only if a PMM administrator sets up database backups in external storage, or turns on PMM Assistant with the model of an external provider. What that party does with the data depends on your agreement with it.

7. How safe is the encryption? 

    It's a must to encrypt all connections to and from the cloud including the data in the cloud storage and PMM does so by default. 

    We use TLS (v1.2 at least) for connections between:

    - Database host to PMM Server (optionally, depending on user configuration)

    - PMM Server to Percona Cloud
    - PMM Server to remote database (optionally, depending on user configuration)
    - End-user to PMM Server web interface/api (self-signed by default)

    For more information about Percona security posture, please refer to our [Trust Center here](https://trust.percona.com/).

