"""Start a disposable test cluster and write its loopback port to stdout."""

import os
from pathlib import Path
import shlex
import socket
import subprocess
import sys


def free_port():
    # Let the OS choose outside reserved ranges, including those on Windows.
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def start(bin_dir, data, log, *options):
    pg_ctl = bin_dir / ("pg_ctl.exe" if os.name == "nt" else "pg_ctl")
    if os.name != "nt":
        options = ("-k", shlex.quote(str(data.parent)), *options)
    for attempt in range(3):
        port = free_port()
        offset = log.stat().st_size if log.exists() else 0
        args = " ".join(("-h 127.0.0.1", f"-p {port}", *options))
        try:
            subprocess.run(
                [pg_ctl, "-D", data, "-l", log, "-o", args, "-w", "start"],
                stdout=sys.stderr, check=True,
            )
            return port
        except subprocess.CalledProcessError:
            # Another process can take the port before postgres binds it.
            # Only retry this failure from this attempt. initdb uses locale C.
            if attempt == 2 or not log.exists():
                raise
            with log.open("rb") as stream:
                stream.seek(offset)
                message = stream.read()
            if (b"could not bind IPv4 address" not in message or
                    b"could not create any TCP/IP sockets" not in message):
                raise
            print(f"PostgreSQL could not bind port {port}, trying another", file=sys.stderr)


if __name__ == "__main__":
    port = start(*(Path(arg) for arg in sys.argv[1:4]), *sys.argv[4:])
    # No trailing carriage return in Git Bash command substitution on Windows.
    sys.stdout.write(str(port))
