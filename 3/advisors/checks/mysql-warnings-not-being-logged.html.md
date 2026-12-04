> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Warnings are not being logged

## Description

The **log_error_verbosity** setting determines if the error log contains ERROR, WARNING, and INFORMATION messages. If WARNING messages are not printed to the error log important information may be ignored.

See [log_error_verbosity](https://dev.mysql.com/doc/refman/8.4/en/server-system-variables.html#sysvar_log_error_verbosity) for more information

## Resolution

Please consider setting **log_error_verbosity** to a value of 2 or larger (log_warnings >= 2 for MariaDB) to avoid ignoring WARNING messages.

## Need more support from Percona?

Percona experts bring years of experience in tackling tough database performance issues and design challenges.
