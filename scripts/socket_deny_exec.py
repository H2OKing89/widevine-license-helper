#!/usr/bin/env python3
"""Apply selected Linux socket syscall denials; this is not a network sandbox.

The probe verifies only a new IPv4 socket is denied. Inherited descriptors and
other mechanisms such as io_uring can still communicate.
"""
import ctypes
import errno
import os
import socket
import sys

if sys.platform != 'linux' or len(sys.argv) < 2:
    raise SystemExit('usage on Linux: socket_deny_exec.py command [args...]')
lib = ctypes.CDLL('libseccomp.so.2', use_errno=True)
lib.seccomp_init.argtypes = [ctypes.c_uint32]
lib.seccomp_init.restype = ctypes.c_void_p
lib.seccomp_syscall_resolve_name.argtypes = [ctypes.c_char_p]
lib.seccomp_syscall_resolve_name.restype = ctypes.c_int
lib.seccomp_rule_add.argtypes = [ctypes.c_void_p, ctypes.c_uint32, ctypes.c_int, ctypes.c_uint]
lib.seccomp_rule_add.restype = ctypes.c_int
lib.seccomp_load.argtypes = [ctypes.c_void_p]
lib.seccomp_load.restype = ctypes.c_int
lib.seccomp_release.argtypes = [ctypes.c_void_p]
ctx = lib.seccomp_init(0x7fff0000)  # SCMP_ACT_ALLOW
if not ctx:
    raise SystemExit('cannot initialize seccomp')
for name in ('socket', 'socketpair', 'connect', 'bind', 'listen', 'accept', 'accept4'):
    number = lib.seccomp_syscall_resolve_name(name.encode())
    if number < 0 or lib.seccomp_rule_add(ctx, 0x00050000 | errno.EPERM, number, 0) != 0:
        raise SystemExit('cannot install seccomp rule: ' + name)
if lib.seccomp_load(ctx) != 0:
    raise SystemExit('cannot load socket-denial filter')
lib.seccomp_release(ctx)
try:
    socket.socket(socket.AF_INET, socket.SOCK_STREAM)
except OSError as error:
    if error.errno != errno.EPERM:
        raise
else:
    raise SystemExit('socket-denial probe unexpectedly succeeded')
print('SOCKET_DENIED_PROBE_OK', file=sys.stderr, flush=True)
os.execvp(sys.argv[1], sys.argv[1:])
