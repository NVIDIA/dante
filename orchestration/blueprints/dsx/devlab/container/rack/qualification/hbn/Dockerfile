# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# The GB200 DPUServiceTemplate selects DOCA HBN 3.5.0. This separate Spark
# qualification process runs its NVUE, PAM, nginx and FRR on Linux links.
FROM nvcr.io/nvidia/doca/doca_hbn@sha256:675ff5bf03acf5e2c777309d9dbe570754d3348be661278df094783f18962d93
COPY configure-image /usr/local/lib/devlab/configure-hbn-image
COPY start /usr/local/lib/devlab/start-hbn
COPY start-nvue /usr/local/lib/devlab/start-nvue
COPY start-peer /usr/local/lib/devlab/start-peer
RUN /bin/bash /usr/local/lib/devlab/configure-hbn-image && \
    rm /etc/ssl/certs/cumulus.pem /etc/ssl/private/cumulus.key
# The stock site client supports self-signed NVUE TLS. Give each instance
# its own key before nginx opens the listener.
CMD ["/bin/bash", "/usr/local/lib/devlab/start-hbn"]
