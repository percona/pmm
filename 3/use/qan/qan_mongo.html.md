> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Stored metrics for MongoDB

MongoDB is conceptually different from relational database management systems, such as MySQL and MariaDB.

Relational database management systems store data in tables that represent single entities. Complex objects are represented by linking tables.

In contrast, MongoDB uses the concept of a document where all essential information for a complex object is stored in one place.

Query Analytics can monitor MongoDB queries. Although MongoDB is not a relational database management system, you analyze its databases and collections in the same interface using the same tools.

Query Analytics stored metrics captures completed MongoDB queries so you can review past performance and find queries to optimize.

For real-time monitoring of currently executing MongoDB operations, see [Real-time Query Analytics](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/QAN-realtime-analytics.md).

To rank the most expensive MongoDB queries across your services, use the [MongoDB Top Queries](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-top-queries.md) dashboard.
