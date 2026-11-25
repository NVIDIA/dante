/* SPDX-License-Identifier: GPL-2.0-or-later */
#ifndef VMCTL_TRACE_H
#define VMCTL_TRACE_H
#include <stdint.h>
#include <stddef.h>

#define VMCTL_TRACE_CAPACITY 4096
/* Native-endian version 1. One writer, serialized by QEMU's BQL. */
typedef struct VMCTLTraceRecord {
    uint64_t sequence, ns, call, operation, phase, arg0, arg1, thread;
} VMCTLTraceRecord;
typedef struct VMCTLTrace {
    uint64_t magic, version, capacity, pid, devfn, vendor, device, reserved;
    VMCTLTraceRecord records[VMCTL_TRACE_CAPACITY];
} VMCTLTrace;

/* A reader accepts only an unchanged, nonzero, even sequence surrounding its
 * record copy. Odd marks replacement of a slot; published sequence/2 is the
 * event number. No allocation, formatting, file I/O, or locks on this path. */
static inline uint64_t vmctl_trace_store(VMCTLTrace *trace, uint64_t *next,
    uint64_t ns, uint64_t call, uint64_t operation, uint64_t phase,
    uint64_t arg0, uint64_t arg1, uint64_t thread)
{
    if (!trace) {
        return 0;
    }
    uint64_t sequence = ++*next;
    VMCTLTraceRecord *record = &trace->records[(sequence - 1) % VMCTL_TRACE_CAPACITY];
    __atomic_store_n(&record->sequence, sequence * 2 - 1, __ATOMIC_SEQ_CST);
    record->ns = ns;
    record->call = call ? call : sequence;
    record->operation = operation;
    record->phase = phase;
    record->arg0 = arg0;
    record->arg1 = arg1;
    record->thread = thread;
    __atomic_store_n(&record->sequence, sequence * 2, __ATOMIC_RELEASE);
    return sequence;
}
#endif
