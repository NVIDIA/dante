// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

type Config struct {
	SSHKeyPath  string `yaml:"ssh_key_path"`
	IPAddress   string `yaml:"ip_address"`
	Port        int    `yaml:"port" default:"22" helptext:"SSH TCP port. If ip_address is in host:port form, that embedded port takes precedence"`
	Fingerprint string `yaml:"fingerprint"`
	User        string `yaml:"user" default:"horde" envalias:"SSH_USER"`
	Password    string `yaml:"password" envalias:"SSH_PASSWORD" secret:"true"`
}
