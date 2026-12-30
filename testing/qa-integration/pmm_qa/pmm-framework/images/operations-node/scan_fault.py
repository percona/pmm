# Installed as sitecustomize.py, so every python3 runs it. It breaks only the Operations for
# MongoDB scan script, the way /etc/pmm-qa-scan-fault says: crash, silent or hang.
import os
import sys


def _scan_fault():
    if "probe_database" not in os.environ.get("NOMAD_META_CONFIG", ""):
        return
    if not sys.argv or not sys.argv[0].endswith("script.py"):
        return
    try:
        with open("/etc/pmm-qa-scan-fault") as mode_file:
            mode = mode_file.read().strip()
    except OSError:
        return
    if mode == "crash":
        sys.stderr.write("Traceback (most recent call last):\nRuntimeError: scan crash from the crash fault node\n")
        sys.stderr.flush()
        os._exit(1)
    elif mode == "silent":
        os._exit(0)
    elif mode == "hang":
        import time

        time.sleep(3600)


_scan_fault()
