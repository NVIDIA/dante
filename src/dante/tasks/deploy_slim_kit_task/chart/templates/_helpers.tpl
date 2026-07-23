{{/*
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
*/}}

{{- define "slim-kit.instanceName" -}}
{{- $index := index . "index" -}}
kit-{{ $index }}
{{- end -}}

{{- define "slim-kit.nodeportName" -}}
{{- $index := index . "index" -}}
kit-nodeport-{{ $index }}
{{- end -}}

{{- define "slim-kit.clusteripName" -}}
{{- $index := index . "index" -}}
kit-clusterip-{{ $index }}
{{- end -}}

{{- define "slim-kit.tlsSecretName" -}}
{{- $index := index . "index" -}}
kit-{{ $index }}-envoy-tls
{{- end -}}

{{- define "slim-kit.commonLabels" -}}
{{- $index := index . "index" -}}
app: kit-{{ $index }}
app.kubernetes.io/name: kit-app
app.kubernetes.io/instance: kit-{{ $index }}
app.kubernetes.io/component: kit-app
{{- end -}}

{{- define "slim-kit.nodeportLabels" -}}
{{- $index := index . "index" -}}
app: kit-nodeport-{{ $index }}
app.kubernetes.io/name: kit-app
app.kubernetes.io/instance: kit-{{ $index }}
app.kubernetes.io/component: kit-app
{{- end -}}
