#!/bin/bash

############################################################
# Help                                                     #
############################################################
Help()
{
   echo "Custom PMM 3 Client installation script. To handle custom installations path and"
   echo "To handle custom installation path and port listening tests"
   echo
   echo "Syntax: pmm3_client_install_tarball.sh [-v X.XX.X] [-p /my/path] [-h|l]"
   echo "options:"
   echo "h     Print this Help."
   echo "v     Installing specified version 3.XX.X or feature build, ex: PR-2734-6fe2553"
   echo "      Also full s3 url to FB tarball is supported"
   echo "p     Installation path. Default: /usr/local/percona/pmm."
   echo "      Sets default version to 3.0.0 if no version specified"
   echo "l     listening custom port mode. Sets default version to 3.0.0 if no version specified"
   echo 'u     PMM-Agent can be updated from tarball: run ./install_tarball script with the “-u” flag.'
   echo '      The configuration file will not be overwritten with “-u” flag while the pmm-agent is updated.'
}

### Defaults
default_path=/usr/local/percona/pmm

# custom path flag and installation are supported from 3.0.0
default_version=3.0.0
min_port_listening_version=3.0.0
port_listening=0
update_flag=""

############################################################
# Process the input options.                               #
############################################################
while getopts "v:p:hlu" option; do
   case $option in
      h) # display Help
        Help
        exit 0
        ;;
      v) # Enter a version
        version=$OPTARG
        ;;
      p) # Enter a custom path
        path=$OPTARG
        ;;
      l) # listening custom port starts from 3.0.0
        port_listening=1
        ;;
      u) # update mode
        update_flag="-u"
        ;;
     \?) # Invalid option
        echo "Error: Invalid option"
        exit 1
        ;;
   esac
done

############################################################
# Post-process args, to ignore the order of the flags      #
############################################################
if [[ -z "${version}" ]]; then
  echo "version is '${version}'"
  if [[ ${port_listening} == 1 ]]; then
    echo ${min_port_listening_version}
    version=${min_port_listening_version}
  else
    version=${default_version}
  fi
else
  ### detect Feature Build code and skip this until folder is extracted
  if [[ "${version}" == *"PR-"* ]]; then
    fb=${version}
  else
    min_ver=$(echo $version | awk -F'.' '{print $2}')
  fi
fi
if [ -z "${path}" ]; then
  path=$default_path
fi
client_tar=pmm-client-${version}.tar.gz
architecture=$(uname -m)
echo $architecture

if [[ "$architecture" == "aarch64" ]]; then
    architecture="arm64"
elif [[ "$architecture" == "x86_64" ]]; then
    architecture="amd64"
fi

if [[ "$architecture" == "arm64" ]]; then
    # TESTING/pmm-arm was never populated by any pipeline; released arm64 client
    # tarballs live on the downloads site with an -aarch64 suffix.
    tarball_url=https://downloads.percona.com/downloads/pmm3/${version}/binary/tarball/pmm-client-${version}-aarch64.tar.gz
elif [[ "$architecture" == "amd64" ]]; then
    tarball_url=https://downloads.percona.com/downloads/TESTING/pmm/${client_tar}
fi

if [ -n "${fb}" ]; then
  client_tar=pmm-client-${fb}.tar.gz
  ### Handle FB url
  if [[ "${fb}" == *"http"* ]]; then
    tarball_url="${fb}"
  else
    tarball_url=https://s3.us-east-2.amazonaws.com/pmm-build-cache/PR-BUILDS/pmm-client/${client_tar}
  fi
fi
### Main program
echo "Downloading ${tarball_url}"
mkdir -p ./tmp/
# One S3 connection can crawl at ~100 KB/s while a new one is fast, so S3 is first held to 1 MB/s.
if [[ "${tarball_url}" != https://*.amazonaws.com/* ]] ||
  ! curl -fsSL --connect-timeout 30 --speed-limit 1048576 --speed-time 30 --retry 3 -o ./tmp/pmm-client.tar.gz "${tarball_url}"; then
  wget -O ./tmp/pmm-client.tar.gz --progress=dot:giga "${tarball_url}" || exit 1
fi
tar -xvf "./tmp/pmm-client.tar.gz" -C ./tmp/
cd ./tmp || exit 1
extracted_folder_name=$(ls -1td pmm-client*/ 2>/dev/null | head -n1)
extracted_folder_name=${extracted_folder_name%/}
echo ${extracted_folder_name}
## for FB extract minor version from folder and check flags are compatible
if [ -n "${fb}" ]; then
  min_ver=$(echo $extracted_folder_name | awk -F'.' '{print $2}')
fi
cd ..
echo "Installing tarball to ${path}"
mkdir -p ${path}
export PMM_DIR=${path}
if [[ $min_ver -lt 30 ]]; then
  cd ./tmp/${extracted_folder_name} || exit 1
  ./install_tarball ${update_flag}
  cd ../../
else
  ./tmp/${extracted_folder_name}/install_tarball ${update_flag}
fi
ln -sf ${path}/bin/pmm-admin /usr/bin/pmm-admin
ln -sf ${path}/bin/pmm-agent /usr/bin/pmm-agent
rm -rf ./tmp/
echo 'Done!'
