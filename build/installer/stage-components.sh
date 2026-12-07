#!/bin/bash
#
# Stages the third-party components of the PMM Server installer. It runs inside an Oracle Linux 9
# container started by build/scripts/build-installer, because it works with the EL9 RPMs the Docker
# image is built from. Every component is written as a tarball rooted at / into $OUT.
#
# Required environment: OUT, CLICKHOUSE_VERSION, NGINX_VERSION, SUPERVISOR_VERSION.

set -o errexit
set -o nounset
set -o pipefail
set -o xtrace

: "${OUT:?}" "${CLICKHOUSE_VERSION:?}" "${NGINX_VERSION:?}" "${SUPERVISOR_VERSION:?}"

# Libraries the host is expected to provide under the same soname: glibc and the libraries that Debian,
# Ubuntu and RHEL all ship in the same ABI. OpenSSL is not among them: the nginx and PostgreSQL builds need
# symbols of the EL9 OpenSSL 3.x that older Debian and Ubuntu releases do not have. Whatever else the components link against is bundled,
# because it is named or versioned differently on Debian (libldap, libcrypt, libicu) or is not installed
# by default (libnuma, liburing, libatomic).
HOST_LIBS='^(ld-linux.*|linux-vdso|libc|libm|libdl|libpthread|librt|libresolv|libutil|libnsl|libgcc_s|libstdc\+\+|libz|libxml2|libxslt|liblz4|libzstd|libreadline|libtinfo|libpam|libpam_misc|libgssapi_krb5|libkrb5|libk5crypto|libkrb5support|libcom_err|libkeyutils|libselinux|libsystemd|libuuid|libpcre2-8|libcap|liblzma|libgcrypt|libgpg-error|libudev|libblkid|libmount|libbz2|libffi|libaudit|libcap-ng|libeconf)\.so'
LIB_DIR=/usr/lib/pmm-server

stage=/stage
dl=/dl
mkdir -p "$stage" "$dl" "$OUT"

microdnf_or_dnf() { dnf -y -q "$@"; }

microdnf_or_dnf install dnf-plugins-core cpio python3-pip findutils tar gzip

cat > /etc/yum.repos.d/pmm-installer.repo <<REPOS
[ppg-18]
name=PostgreSQL 18
baseurl=http://repo.percona.com/ppg-18/yum/release/9/RPMS/\$basearch/
gpgcheck=0

[clickhouse]
name=ClickHouse
baseurl=https://packages.clickhouse.com/rpm/stable/
gpgcheck=0

[nginx-stable]
name=nginx
baseurl=https://nginx.org/packages/rhel/9/\$basearch/
gpgcheck=0
module_hotfixes=1
REPOS

extract_rpms() {
    local name=$1
    shift

    rm -rf "$stage/$name"
    mkdir -p "$stage/$name"
    for rpm in "$@"; do
        rpm2cpio "$rpm" | (cd "$stage/$name" && cpio -idmu --quiet --no-absolute-filenames)
    done
}

pack() {
    local name=$1

    tar -C "$stage/$name" --owner=0 --group=0 --numeric-owner -czf "$OUT/$name.tar.gz" .
}

# PostgreSQL: the server, the client tools, contrib (pg_stat_statements) and libpq.
dnf -y -q download --destdir "$dl/pg" \
    percona-postgresql18 percona-postgresql18-libs percona-postgresql18-server percona-postgresql18-contrib
extract_rpms postgresql "$dl"/pg/*.rpm

# PMM uses none of the procedural languages, and their modules would pull Perl and Python into the bundle.
find "$stage/postgresql" \( -name '*plperl*' -o -name '*plpython*' -o -name '*pltcl*' \) -delete

# nginx and ClickHouse come from the same pinned versions as the Docker image.
dnf -y -q download --destdir "$dl/nginx" "nginx-${NGINX_VERSION}"
extract_rpms nginx "$dl"/nginx/*.rpm

# The repository has no per-arch path, so both architectures have to be told apart.
dnf -y -q download --arch "$(uname -m)" --arch noarch --destdir "$dl/ch" \
    "clickhouse-common-static-${CLICKHOUSE_VERSION}" "clickhouse-server-${CLICKHOUSE_VERSION}" "clickhouse-client-${CLICKHOUSE_VERSION}"
extract_rpms clickhouse "$dl"/ch/*.rpm
# Not used by PMM, and the image drops it too.
rm -f "$stage/clickhouse/usr/bin/clickhouse-odbc-bridge"
# Configuration comes from build/ansible.
rm -rf "$stage/clickhouse/etc"

# Install the RPMs here only so that ldd can resolve what they link against.
dnf -y -q install "$dl"/pg/*.rpm "$dl"/nginx/*.rpm || true

mkdir -p "$stage/libs$LIB_DIR"
for binary in "$stage"/postgresql/usr/pgsql-18/bin/* "$stage"/postgresql/usr/pgsql-18/lib/*.so "$stage"/nginx/usr/sbin/nginx; do
    LD_LIBRARY_PATH="$stage/postgresql/usr/pgsql-18/lib" ldd "$binary" 2> /dev/null || true
done | awk '$3 ~ /^\// { print $3 }' | sort -u | while read -r lib; do
    base=$(basename "$lib")
    # What the RPMs ship themselves stays where it is: /usr/pgsql-18/lib is on the library path at run time.
    if [[ $lib != "$stage"/* && ! $base =~ $HOST_LIBS ]]; then
        # Copy the real file under the soname it is looked up by.
        cp -L "$lib" "$stage/libs$LIB_DIR/$base"
    fi
done
ls -la "$stage/libs$LIB_DIR"

# Fail the build rather than ship a bundle whose binaries cannot start: with the bundled libraries
# and the host-provided ones of this container, nothing may be left unresolved.
unresolved=$(for binary in "$stage"/postgresql/usr/pgsql-18/bin/* "$stage"/nginx/usr/sbin/nginx; do
    LD_LIBRARY_PATH="$stage/postgresql/usr/pgsql-18/lib:$stage/libs$LIB_DIR" ldd "$binary" 2> /dev/null | grep 'not found' || true
done | sort -u)
if [ -n "$unresolved" ]; then
    echo "Unresolved libraries:" >&2
    echo "$unresolved" >&2
    exit 1
fi

# Supervisor is pure Python and runs on the host's python3, which is why that is a host dependency.
# setuptools provides pkg_resources, which supervisor 4.2 imports and recent Pythons no longer ship.
mkdir -p "$stage/supervisor$LIB_DIR/python" "$stage/supervisor/usr/bin"
python3 -m pip install --quiet --no-cache-dir --target "$stage/supervisor$LIB_DIR/python" \
    "supervisor==${SUPERVISOR_VERSION}" 'setuptools<81'
rm -rf "$stage/supervisor$LIB_DIR/python/bin" "$stage"/supervisor"$LIB_DIR"/python/*.dist-info/RECORD
for entry in supervisord:supervisord supervisorctl:supervisorctl; do
    cat > "$stage/supervisor/usr/bin/${entry%%:*}" <<WRAPPER
#!/bin/sh
exec python3 -c 'import sys; sys.path.insert(0, "$LIB_DIR/python"); from supervisor.${entry##*:} import main; main()' "\$@"
WRAPPER
    chmod 0755 "$stage/supervisor/usr/bin/${entry%%:*}"
done

for name in postgresql nginx clickhouse libs supervisor; do
    pack "$name"
done
ls -la "$OUT"
