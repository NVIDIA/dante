# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: MIT
"""Install the board operation in the checksum-verified libvirt actor."""
from pathlib import Path
import shutil
import sys

module = Path(sys.argv[1]) / 'crates/bmc-mock/src/libvirt/mod.rs'
source = module.read_text()
for anchor, addition in (
    ('enum SessionRequest {', '\n    BoardCycle { reply: oneshot::Sender<Result<(), ActionError>> },'),
    ('match request {', '\n            SessionRequest::BoardCycle { reply } => { let _ = reply.send(self.board_cycle().await); }'),
):
    if source.count(anchor) != 1:
        raise SystemExit(f'unexpected libvirt actor layout at {anchor}')
    source = source.replace(anchor, anchor + addition)
shutil.copyfile(Path(__file__).with_name('board-session.rs'), module.with_name('board-session.rs'))
module.write_text(source + '\ninclude!("board-session.rs");\n')
