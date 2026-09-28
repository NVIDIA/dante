/* SPDX-License-Identifier: GPL-2.0-or-later */
#include "../vmctl-trace.h"
#include <assert.h>
#include <stdlib.h>

int main(void)
{
    _Static_assert(sizeof(VMCTLTraceRecord) == 64, "record format");
    _Static_assert(offsetof(VMCTLTrace, records) == 64, "header format");
    VMCTLTrace *trace = calloc(1, sizeof(*trace));
    assert(trace);
    uint64_t next = 0;
    assert(vmctl_trace_store(NULL, &next, 1, 0, 1, 1, 0, 0, 1) == 0);
    assert(next == 0);
    uint64_t call = vmctl_trace_store(trace, &next, 100, 0, 2, 1, 4096, 8, 7);
    assert(call == 1);
    vmctl_trace_store(trace, &next, 200, call, 2, 3, 0, 0, 7);
    assert(trace->records[0].call == trace->records[1].call);
    assert(trace->records[0].arg0 == 4096 && trace->records[0].arg1 == 8);
    assert(trace->records[1].ns - trace->records[0].ns == 100);
    for (uint64_t i = 3; i <= VMCTL_TRACE_CAPACITY + 17; ++i) {
        vmctl_trace_store(trace, &next, i, 0, 6, 4, i, 0, 9);
    }
    for (uint64_t i = 0; i < VMCTL_TRACE_CAPACITY; ++i) {
        VMCTLTraceRecord *r = &trace->records[i];
        assert(r->sequence != 0 && !(r->sequence & 1));
        uint64_t event = r->sequence / 2;
        assert(event > 17 && event <= VMCTL_TRACE_CAPACITY + 17);
        assert((event - 1) % VMCTL_TRACE_CAPACITY == i);
        assert(r->arg0 == event && r->ns == event && r->thread == 9);
    }
    free(trace);
    return 0;
}
