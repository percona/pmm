# Installed as the standard library's sitecustomize.py, so it runs in every python3 and venv.
# On a node whose /etc/pmm-qa-scan-fault names crash, silent or hang, it breaks the
# Operations for MongoDB scan script that way, and leaves every other program alone.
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
