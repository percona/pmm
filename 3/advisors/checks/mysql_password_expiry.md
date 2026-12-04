> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# MySQL expired passwords

## Description

MySQL provides a password-expiration capability, which enables database administrators to require users to reset their passwords. When the password expires, the server either disconnects the client or restricts the client to a sandbox mode. In this mode, the client can only reset the expired password. Such scenarios impact the application users and this check helps prevent them.

## Resolution

Change the user account password with [ALTER USER](https://dev.mysql.com/doc/refman/8.4/en/alter-user.html) or [SET PASSWORD](https://dev.mysql.com/doc/refman/8.4/en/set-password.html) command. This action restores normal access for the session, as well as for subsequent connections that use the account.

## Need more support from Percona?

Percona experts bring years of experience in tackling tough database performance issues and design challenges.
