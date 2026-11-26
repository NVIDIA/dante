#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-or-later
"""Read a stable snapshot of a vmctl PCI trace, including while QEMU is stuck."""
import argparse
import json
import mmap
import struct

MAGIC = 0x564D43544C545243
OPS = {1: "read", 2: "write", 3: "events", 4: "poll", 5: "irq", 6: "pending", 7: "msix"}
PHASES = {1: "entry", 2: "backend_return", 3: "exit", 4: "observation"}


def snapshot(path):
    with open(path, "rb") as stream:
        with mmap.mmap(stream.fileno(), 0, access=mmap.ACCESS_READ) as data:
            if len(data) < 64:
                raise ValueError("trace header is incomplete")
            order = "<" if struct.unpack_from("<Q", data)[0] == MAGIC else ">"
            header = struct.unpack_from(order + "8Q", data)
            magic, version, capacity, pid, devfn, vendor, device, _ = header
            if magic != MAGIC or version != 1 or capacity != 4096:
                raise ValueError("unsupported or incomplete trace header")
            if len(data) != 64 + capacity * 64:
                raise ValueError("trace size does not match header")
            records = []
            for slot in range(capacity):
                offset = 64 + slot * 64
                before = struct.unpack_from(order + "Q", data, offset)[0]
                record = struct.unpack(order + "8Q", data[offset:offset + 64])
                after = struct.unpack_from(order + "Q", data, offset)[0]
                if before and not before & 1 and before == record[0] == after:
                    seq, ns, call, op, phase, arg0, arg1, thread = record
                    records.append(dict(event=seq // 2, ns=ns, call=call,
                                        operation=OPS.get(op, op), phase=PHASES.get(phase, phase),
                                        arg0=arg0, arg1=arg1, thread=thread))
            records.sort(key=lambda item: item["event"])
            return dict(pid=pid, devfn=devfn, vendor=vendor, device=device,
                        capacity=capacity), records


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("trace")
    args = parser.parse_args()
    try:
        header, records = snapshot(args.trace)
    except (OSError, ValueError, struct.error) as error:
        parser.error(str(error))
    print(json.dumps({"header": header}))
    for record in records:
        print(json.dumps(record))


if __name__ == "__main__":
    main()
