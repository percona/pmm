# check=skip=InvalidDefaultArgInFrom
# An empty Rocky Linux 9 or Ubuntu 24.04 host for the Operations for MongoDB tests; PMM Client and faults are applied at run time.
ARG BASE_OS

FROM ${BASE_OS}

COPY scan_fault.py /tmp/scan_fault.py

# Rocky gets the scan fault hook, inert until a fault node writes its mode file, and
# a 0400 /etc/shadow: sudo's unix_chkpwd cannot read Rocky's 0000 one under Ubuntu's AppArmor.
RUN set -eux; \
    if command -v dnf >/dev/null; then \
        dnf install -y systemd sudo python3 python3-pip iproute procps-ng findutils gzip tar; \
        dnf clean all; \
        rm -rf /var/cache/dnf; \
        chmod 0400 /etc/shadow; \
        stdlib=$(python3 -c 'import sysconfig; print(sysconfig.get_paths()["stdlib"])'); \
        test ! -e "$stdlib/sitecustomize.py"; \
        install -m 0644 /tmp/scan_fault.py "$stdlib/sitecustomize.py"; \
    else \
        apt-get update; \
        DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates curl gnupg \
            dbus iproute2 procps python3 python3-pip python3-venv sudo systemd systemd-sysv; \
        rm -rf /var/lib/apt/lists/*; \
    fi; \
    rm /tmp/scan_fault.py; \
    python3 -m venv /tmp/venv-check; \
    rm -rf /tmp/venv-check

# --privileged shows the host's ttys, where getty can fail and fail the boot.
RUN systemctl mask getty.target

STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
