> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# MySQL secure transport only

## Description

Checks if connections from a client are required to use secure transport. Enabling **require_secure_transport** allows only TCP/IP connections that are encrypted by TLS/SSL, or a socket in Linux. Non-secure connections are rejected.

For more information: [Using encrypted connections](https://dev.mysql.com/doc/mysql-security-excerpt/8.4/en/using-encrypted-connections.html)

## Resolution

Consider enabling secure transport.

## Need more support from Percona?

Percona experts bring years of experience in tackling tough database performance issues and design challenges.
