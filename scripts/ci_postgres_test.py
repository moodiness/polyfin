"""Check test cluster port selection and startup failures offline."""

from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import ci_postgres


BIND_ERROR = (
    b'LOG:  could not bind IPv4 address "127.0.0.1": Permission denied\r\n'
    b'FATAL:  could not create any TCP/IP sockets\r\n'
)


class StartPostgres(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.log = self.root / "postgresql.log"
        self.attempts = []

    def start(self, *failures):
        def run(command, **kwargs):
            self.assertTrue(kwargs["check"])
            self.assertEqual(command[-2:], ["-w", "start"])
            self.attempts.append(command[command.index("-o") + 1])
            if len(self.attempts) <= len(failures):
                with self.log.open("ab") as stream:
                    stream.write(failures[len(self.attempts) - 1])
                raise subprocess.CalledProcessError(1, command)

        with patch("ci_postgres.subprocess.run", run):
            return ci_postgres.start(self.root / "bin", self.root / "data", self.log, "-F")

    def test_ephemeral_loopback_port(self):
        port = self.start()
        self.assertTrue(0 < port <= 65535)
        self.assertIn(f"-h 127.0.0.1 -p {port} ", self.attempts[0])

    @patch("ci_postgres.free_port", side_effect=[50123, 50321])
    def test_new_port_after_bind_failure(self, _):
        self.assertEqual(self.start(BIND_ERROR), 50321)
        for args, port in zip(self.attempts, (50123, 50321)):
            self.assertIn(f"-p {port} ", args)
            self.assertTrue(args.endswith(" -F"))

    def test_stale_log_cannot_trigger_retry(self):
        with self.assertRaises(subprocess.CalledProcessError):
            self.start(BIND_ERROR, b"FATAL:  invalid configuration\n")
        self.assertEqual(len(self.attempts), 2)

    def test_persistent_failure_stops(self):
        with self.assertRaises(subprocess.CalledProcessError):
            self.start(*([BIND_ERROR] * 4))
        self.assertEqual(len(self.attempts), 3)


if __name__ == "__main__":
    unittest.main()
