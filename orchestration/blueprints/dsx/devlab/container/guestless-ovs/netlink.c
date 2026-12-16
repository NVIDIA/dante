// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
#define _GNU_SOURCE
#include <errno.h>
#include <sys/socket.h>
#include <sys/syscall.h>
#include <unistd.h>

// The initial user namespace owns the forced buffer options. Use the ordinary
// socket option when it can provide the entire requested buffer to nl2docad
// (netlink) or neighmgrd (receive buffer on its ARP snooping socket).
int setsockopt(int fd, int level, int option, const void *value, socklen_t length)
{
    int rc = syscall(SYS_setsockopt, fd, level, option, value, length);
    if (rc == 0 || errno != EPERM || level != SOL_SOCKET || length != sizeof(int) ||
        (option != SO_RCVBUFFORCE && option != SO_SNDBUFFORCE))
        return rc;

    int domain = 0;
    socklen_t size = sizeof(domain);
    if (getsockopt(fd, level, SO_DOMAIN, &domain, &size) ||
        (domain != AF_NETLINK && !(domain == AF_PACKET && option == SO_RCVBUFFORCE))) {
        errno = EPERM;
        return -1;
    }
    int requested = *(const int *)value;
    option = option == SO_RCVBUFFORCE ? SO_RCVBUF : SO_SNDBUF;
    if (syscall(SYS_setsockopt, fd, level, option, value, length))
        return -1;
    int allocated = 0;
    if (getsockopt(fd, level, option, &allocated, &size))
        return -1;
    // Linux includes bookkeeping space and returns twice the requested size.
    if (requested <= 0 || allocated / 2 < requested) {
        errno = ENOBUFS;
        return -1;
    }
    return 0;
}
