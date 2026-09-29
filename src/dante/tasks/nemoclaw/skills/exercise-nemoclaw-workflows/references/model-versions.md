# Nemotron selections

Spark defaults were refreshed on 2026-09-29. Pin runtime releases after checking
the registry; a NIM documentation version is not necessarily an image tag.

| Runtime | Spark model | Runtime image |
| --- | --- | --- |
| Ollama | `nemotron-3.5-lightning:30b` | `ollama/ollama:latest` |
| vLLM | `nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4` | `vllm/vllm-openai:v0.27.1` |
| NIM | `nvidia/nemotron-3.5-lightning-30b-a3b` | `nvcr.io/nim/nvidia/nemotron-3.5-lightning-30b-a3b:2.0.13` |

Use the Lightning NVFP4 Hugging Face tokenizer for all three Spark paths.
The Ollama model uses GGUF quantization; sharing a tokenizer does not make its
weight format or numerics identical to vLLM/NIM.

The NIM 2.0.13 index digest is
`sha256:1d8fcf725f518f9a007dbde15ada71db56c21e72f06ddf40a894971ddc2257f4`;
its ARM64 manifest is
`sha256:651fc863eb97a6b54981035b74b53e0e405ce9a8bf16aec47066e2c351c740bb`.
The vLLM recipe image has an ARM64 manifest too. Keep image pulls enabled when
refreshing versions; retained model volumes still avoid downloading unchanged
weights. A new model requires an initial download even with old caches present.

Spark vLLM uses Marlin MoE, FP8 KV cache, FlashInfer Mamba with aligned cache,
`nemotron_v3` reasoning and `qwen3_coder` automatic tool calling. The generated
context cap stays at 65536, memory utilization at 0.80, and concurrency at 8.
Speculative decoding is optional and is not enabled by the generator.

Spark NIM passes the reasoning/tool parsers and limits through
`NIM_PASSTHROUGH_ARGS`, with memory utilization 0.75, context 65536 and 8 sequences.
Profile selection remains native to NIM. Both servers default
`chat_template_kwargs.enable_thinking` to false so short smoke requests produce
visible answer tokens. Callers can explicitly enable thinking with a sufficient
output budget. Ollama's direct AIPerf target uses `reasoning_effort: "none"`.

The 24 GB A10G CSP profile remains a separate hardware baseline: Nano 4B for
Ollama and Nano 9B v2 for vLLM/NIM. Do not imply those are the latest family
release or replace them with the Spark defaults without validating memory fit.

Sources:

- [Ollama Lightning model](https://ollama.com/library/nemotron-3.5-lightning)
- [NVIDIA Lightning model card and Spark vLLM recipe](https://huggingface.co/nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4)
- [NIM registry catalog](https://catalog.ngc.nvidia.com/orgs/nim/teams/nvidia/containers/nemotron-3.5-lightning-30b-a3b)
- [NIM hardware support matrix](https://docs.nvidia.com/nim/large-language-models/latest/reference/support-matrix.html)
- [NIM Lightning runtime guidance](https://docs.nvidia.com/nim/large-language-models/2.0.10/get-started/advanced/get-started-nemotron-3.5-lightning.html)
