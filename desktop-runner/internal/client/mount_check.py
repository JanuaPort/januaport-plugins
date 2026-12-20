"""Vor dem ersten Jobrahmen im Mount-Namespace des Wächters, Python -I -S -B."""
import os
import sys


def valid(lines, target):
    matches = []
    for line in lines:
        fields = line.split()
        if fields[4].startswith(target + "/"):
            return False
        if fields[4] == target:
            matches.append(set(fields[5].split(",")))
    return (len(matches) == 1 and {"ro", "nosuid", "nodev"} <= matches[0]
            and "noexec" not in matches[0])


with open("/proc/self/mountinfo", encoding="ascii", errors="replace") as mounts:
    if not valid(mounts, sys.argv[1]):
        sys.exit(78)
guard = "/usr/local/bin/script-runner"
os.execv(guard, [guard, "guard", "--kanal", "stdio"])
