# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import hashlib
from urllib import request

marbles = "https://omniverse-content-production.s3.us-west-2.amazonaws.com/Samples/Examples/2024_1/Rendering/Marbles/Marbles_Assets.usd"

def hash_of_url(url):
    sha256 = hashlib.sha256()
    with request.urlopen(url) as response:
        while True:
            chunk = response.read(8192)  # 8KB chunks
            if not chunk:
                break
            sha256.update(chunk)
    return sha256.hexdigest()

print(hash_of_url(marbles))
