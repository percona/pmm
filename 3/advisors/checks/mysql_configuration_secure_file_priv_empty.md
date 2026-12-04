> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# MySQL secure_file_priv configuration option empty check

## Description

The option **secure_file_priv** defaults to NULL, which essentially allows users with FILE privilege to create files at any location where MySQL server has Write permission. This is considered less secure and goes against Percona’s Best Practices.

## Resolution

To provide a more secure installation, the scope of FILE privilege should be restricted using a secure default value for **–secure-file-priv**. Edit **my.cnf** to provide secure-file-priv configuration and provide a specific location for users with FILE privileges to create files. This is not a dynamic variable and will need an instance reboot.

## Need more support from Percona?

Percona experts bring years of experience in tackling tough database performance issues and design challenges.
