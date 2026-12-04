> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Grafana HTTPS secure cookies

To enable:

1. Start a shell within the Docker container.

   ```sh
   docker exec -it pmm-server bash
   ```

1. Edit `/etc/grafana/grafana.ini`.

1. Enable `cookie_secure` and set the value to `true`.

1. Restart Grafana.

   ```sh
   supervisorctl restart grafana
   ```
