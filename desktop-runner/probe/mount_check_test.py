"""V3 mit dem Einstiegscode aus dem CLI-Adapter, ohne Container."""
import io
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

CHECK = (Path(__file__).parents[1] / "internal/client/mount_check.py").read_text(encoding="utf-8")
TARGET = "/libs/" + "a" * 64


def accepted(code, flags, target=TARGET, extra=""):
    line = f"1 0 8:1 / {target} {flags} - ext4 /dev/x rw\n"
    with patch.object(sys, "argv", ["-c", TARGET]), patch("os.execv") as start:
        def mounts(path, **kwargs):
            assert path == "/proc/self/mountinfo"
            return io.StringIO(line + extra)
        try:
            exec(code, {"open": mounts})
        except SystemExit as exc:
            assert exc.code == 78
            start.assert_not_called()
            return False
        guard = "/usr/local/bin/script-runner"
        start.assert_called_once_with(guard, [guard, "guard", "--kanal", "stdio"])
        return True


class MountTest(unittest.TestCase):
    def test_flags(self):
        flags = "ro,nosuid,nodev"
        self.assertTrue(accepted(CHECK, flags))
        for flag in flags.split(","):
            missing = flags.replace(flag, "rw" if flag == "ro" else "relatime")
            self.assertFalse(accepted(CHECK, missing))
            self.assertTrue(accepted(CHECK.replace(f'"{flag}"', '"relatime"' if flag != "ro" else '"rw"'), missing))
        self.assertFalse(accepted(CHECK, flags + ",noexec"))
        self.assertFalse(accepted(CHECK, flags, "/libs"))
        for suffix in ("", "/sub"):
            self.assertFalse(accepted(CHECK, flags, extra=f"2 1 8:2 / {TARGET}{suffix} rw - ext4 x rw\n"))


if __name__ == "__main__":
    unittest.main()
