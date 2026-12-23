import fs from 'node:fs';
import CliHelper from '@helpers/cli.helper';

export type IostatRow = Record<string, number>;

export interface DiskLoadWindow {
  iostat: Record<string, IostatRow>;
  // Dashboard URL parameters from the end of the iostat window, on a 5-minute boundary so Grafana's 5m step
  // has a point exactly there.
  range: { from: string; interval: string; to: string };
}

export interface CombinedIostat {
  bandwidth: number;
  latency: number;
  maxUtilPercent: number;
  readLatency: number;
  readMergeRatio: number;
  readOps: number;
  readSize: number;
  writeLatency: number;
  writeMergeRatio: number;
  writeOps: number;
  writeSize: number;
}

// node_exporter's default --collector.diskstats.device-exclude: these never reach PMM.
const ignoredByNodeExporter = /^(z?ram|loop|fd|(h|s|v|xv)d[a-z]|nvme\d+n\d+p)\d+$/;
const stackedDevice = /^(dm-|md)/;
const sum = (rows: IostatRow[], column: string) => rows.reduce((total, row) => total + row[column], 0);

// What the dashboards add up: every device PMM collects, except LVM (dm-*) and software RAID (md*).
export const combinePhysicalDisks = (iostat: Record<string, IostatRow>): CombinedIostat => {
  const devices = Object.keys(iostat).filter(
    (device) => !ignoredByNodeExporter.test(device) && !stackedDevice.test(device),
  );
  const rows = devices.map((device) => iostat[device]);
  const readOps = sum(rows, 'r/s');
  const writeOps = sum(rows, 'w/s');
  const readTime = rows.reduce((total, row) => total + row['r/s'] * row['r_await'], 0) / 1_000;
  const writeTime = rows.reduce((total, row) => total + row['w/s'] * row['w_await'], 0) / 1_000;

  return {
    bandwidth: (sum(rows, 'rkB/s') + sum(rows, 'wkB/s')) * 1_024,
    latency: (readTime + writeTime) / (readOps + writeOps),
    maxUtilPercent: Math.max(...rows.map((row) => row['%util'])),
    readLatency: readTime / readOps,
    readMergeRatio: 1 + sum(rows, 'rrqm/s') / readOps,
    readOps,
    readSize: (sum(rows, 'rkB/s') * 1_024) / readOps,
    writeLatency: writeTime / writeOps,
    writeMergeRatio: 1 + sum(rows, 'wrqm/s') / writeOps,
    writeOps,
    writeSize: (sum(rows, 'wkB/s') * 1_024) / writeOps,
  };
};

export default class DiskLoadHelper {
  readonly workDirs = { twoDisks: '/var/tmp/pmm-io-two-disks' };

  constructor(private readonly cliHelper: CliHelper) {}

  // node_exporter collects nbd devices, unlike loop devices. Returns its path, such as /dev/nbd0.
  attachNbdDisk = (workDir: string) => {
    this.cliHelper
      .execute(
        'sudo modprobe nbd max_part=0 2>/dev/null || { sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq linux-modules-extra-$(uname -r) && sudo modprobe nbd max_part=0; }',
      )
      .assertSuccess();
    this.cliHelper
      .execute(
        `truncate -s 2G ${workDir}/b.img && for nbd in /sys/block/nbd*; do [ -e $nbd/pid ] || { echo /dev/\${nbd##*/} > ${workDir}/nbd; break; }; done && sudo qemu-nbd --connect=$(cat ${workDir}/nbd) --format=raw --cache=none ${workDir}/b.img && for i in $(seq 20); do [ -e /sys/block/$(basename $(cat ${workDir}/nbd))/pid ] && break; sleep 0.5; done`,
      )
      .assertSuccess();

    return this.cliHelper.execSilent(`cat ${workDir}/nbd`).assertSuccess().stdout.trim();
  };

  // Safe when nothing was attached.
  detachNbdDisk = (workDir: string) =>
    this.cliHelper
      .execute(`[ ! -f ${workDir}/nbd ] || sudo qemu-nbd --disconnect $(cat ${workDir}/nbd)`)
      .assertSuccess();

  // The whole disk under the filesystem holding dir: sda for /dev/sda1, nbd0 for an unpartitioned /dev/nbd0.
  diskOf = (dir: string) =>
    this.cliHelper
      .execSilent(
        `lsblk -nro MAJ:MIN,NAME,PKNAME | awk -v dev="$(findmnt -no MAJ:MIN -T ${dir} | tr -d " ")" '$1 == dev { print ($3 == "" ? $2 : $3) }'`,
      )
      .assertSuccess()
      .stdout.trim();

  installTools = () =>
    this.cliHelper
      .execute(
        'for tool in fio iostat qemu-nbd; do command -v $tool >/dev/null || missing=1; done; [ -z "$missing" ] || { sudo apt-get update -qq && sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq fio sysstat qemu-utils; }',
      )
      .assertSuccess();

  // Returns running, done, or why the load failed. The bracket keeps pgrep from matching the shell that runs it.
  loadStatus = (workDir: string) =>
    this.cliHelper
      .execSilent(
        `if pgrep -f '[b]ash ${workDir}/load.sh' >/dev/null; then echo running; elif [ -f ${workDir}/done ]; then echo done; elif [ -f ${workDir}/failed ]; then cat ${workDir}/failed; else echo "load.sh stopped: $(tail -3 ${workDir}/load.log)"; fi`,
      )
      .stdout.trim();

  makeWorkDir = (workDir: string) =>
    this.cliHelper.execute(`sudo mkdir -p ${workDir} && sudo chmod 777 ${workDir}`).assertSuccess();

  readLoadWindow = (workDir: string): DiskLoadWindow => {
    const read = (file: string) =>
      this.cliHelper.execSilent(`cat ${workDir}/${file}`).assertSuccess().stdout.trim();
    const lines = read('iostat.txt').split('\n');
    const header = lines.find((line) => line.startsWith('Device'))?.split(/\s+/) ?? [];
    const iostat: Record<string, IostatRow> = {};

    for (const fields of lines.map((line) => line.trim().split(/\s+/))) {
      if (fields.length === header.length && fields[0] !== 'Device') {
        iostat[fields[0]] = Object.fromEntries(
          header.slice(1).map((column, i) => [column, Number(fields[i + 1])]),
        );
      }
    }

    const end = Math.floor(Number(read('iostat_end')) / 300) * 300;

    return {
      iostat,
      range: { from: String(end * 1_000), interval: '5m', to: String((end + 60) * 1_000) },
    };
  };

  removeWorkDirs = (...workDirs: string[]) => {
    for (const workDir of workDirs) this.cliHelper.execute(`sudo rm -rf ${workDir}`).assertSuccess();
  };

  // Steady fio load for 10 minutes: 3 minutes to settle, then iostat over the 5 minutes that end on a 5-minute boundary.
  // Runs detached from an existing workDir; loadStatus is done when every fio job exits 0, 2 minutes after the iostat window.
  startAlignedLoad = (workDir: string, fioJobs: Record<string, string>, prepare: string[] = []) => {
    const names = Object.keys(fioJobs);
    const script = [
      'set -u',
      `cd ${workDir}`,
      'fail() { echo "$1" > failed; exit 1; }',
      ...prepare.map((command) => `${command} || fail "prepare exited $?: ${command}"`),
      'sync; sleep 20',
      'while [ $(( ($(date +%s) + 180) % 300 )) -ne 0 ]; do sleep 1; done',
      'date +%s > fio_start',
      ...Object.entries(fioJobs).map(
        ([name, args]) =>
          `fio --name=pmm-io-${name} ${args} --ioengine=libaio --time_based --runtime=600 --output=fio-${name}.txt & pid_${name}=$!`,
      ),
      'while [ $(( $(date +%s) % 300 )) -ne 0 ]; do sleep 0.2; done',
      'iostat -dxyt 300 1 > iostat.txt || fail "iostat exited $?"',
      'date +%s > iostat_end',
      ...names.map((name) => `wait $pid_${name}; echo "${name} $?" >> fio_exit`),
      `grep -qv ' 0$' fio_exit && fail "fio jobs exited: $(tr '\\n' ' ' < fio_exit)"`,
      'touch done',
    ];

    fs.writeFileSync(`${workDir}/load.sh`, `${script.join('\n')}\n`);
    this.cliHelper
      .execute(`sudo setsid nohup bash ${workDir}/load.sh > ${workDir}/load.log 2>&1 < /dev/null &`)
      .assertSuccess();
  };

  // The bracket keeps pkill from matching the shell that runs it.
  stopLoad = () => {
    this.cliHelper.execute(
      `sudo pkill -f '[p]mm-io-.*/load.sh' || true; sudo pkill -f '[i]ostat -dxyt 300 1' || true`,
    );
    this.cliHelper
      .execute(
        `sudo pkill -f -- '--name=[p]mm-io-' || true; for i in $(seq 30); do pgrep -f -- '--name=[p]mm-io-' >/dev/null || break; sleep 1; done; ! pgrep -f -- '--name=[p]mm-io-'`,
      )
      .assertSuccess();
  };

  // The prepare step writes both first, so disk B's backing file holds data instead of holes.
  twoDiskLoad = (fileA: string, fileB: string) => ({
    jobs: {
      a: `--filename=${fileA} --size=2G --direct=1 --rw=randrw --bs=4k --iodepth=4 --rate_iops=300`,
      b: `--filename=${fileB} --size=2G --direct=1 --rw=rw --bs=128k --iodepth=16`,
    },
    prepare: [fileA, fileB].map(
      (file, i) =>
        `fio --name=pmm-io-prepare-${i} --filename=${file} --size=2G --rw=write --bs=1M --direct=1 >/dev/null`,
    ),
  });
}
