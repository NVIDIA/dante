// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { useEffect, useRef, useState } from "react";
import "./ManagedVMs.css";
import ManagedVMInventory from "./ManagedVMInventory";
import type { PowerOperation } from "./ManagedVMInventory";

type Job = {
  registrationAttempted?: boolean;
  id: string;
  name: string;
  cpus: number;
  memoryMiB: number;
  registerExpectedMachine: boolean;
  status: string;
  stage: string;
  message: string;
  createdAt: string;
  updatedAt: string;
  hostName?: string;
  stack?: string;
  expectedMachineId?: string;
  machineId?: string;
  machineStatus?: string;
};
type Snapshot = {
  enabled: boolean;
  creationEnabled?: boolean;
  powerEnabled?: boolean;
  powerOperations?: PowerOperation[];
  active?: boolean;
  csrfToken?: string;
  jobs: Job[];
};
const phases = [
  "Create VM group",
  "Prepare boot",
  "Register with NICo",
  "Discover machine",
];
function progress(job: Job) {
  if (job.status === "complete") return job.registerExpectedMachine ? 4 : 2;
  if (job.expectedMachineId) return 3;
  if (job.stage === "Registering" || job.stage === "VM created") return 2;
  if (["Preparing boot", "Booting DPU", "Preparing host"].includes(job.stage))
    return 1;
  return 0;
}
export default function ManagedVMs() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [error, setError] = useState("");
  const [pollError, setPollError] = useState("");
  const [sending, setSending] = useState(false);
  const [name, setName] = useState("");
  const [cpus, setCPUs] = useState(1);
  const [memory, setMemory] = useState(16);
  const [register, setRegister] = useState(true);
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    let timer: ReturnType<typeof setTimeout>;
    const controller = new AbortController();
    async function refresh() {
      try {
        const r = await fetch("/api/managed-vms", {
          cache: "no-store",
          signal: controller.signal,
        });
        if (!r.ok) throw new Error("Could not read VM jobs");
        const data = await r.json();
        if (active.current) {
          setSnapshot(data);
          setPollError("");
        }
      } catch (e) {
        if (active.current)
          setPollError(
            e instanceof Error ? e.message : "Could not refresh jobs",
          );
      } finally {
        if (active.current) timer = setTimeout(refresh, 3000);
      }
    }
    void refresh();
    return () => {
      active.current = false;
      controller.abort();
      clearTimeout(timer);
    };
  }, []);
  async function create(event: React.FormEvent) {
    event.preventDefault();
    if (sending || snapshot?.active || snapshot?.creationEnabled === false) return;
    setSending(true);
    setError("");
    try {
      const r = await fetch("/api/managed-vms", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Dante-VM-Token": snapshot?.csrfToken || "",
        },
        body: JSON.stringify({
          name: name.trim(),
          cpus,
          memoryMiB: memory * 1024,
          registerExpectedMachine: register,
        }),
      });
      if (!r.ok) throw new Error((await r.text()).trim());
      const job: Job = await r.json();
      if (active.current) {
        setSnapshot((s) =>
          s ? { ...s, active: true, jobs: [job, ...s.jobs] } : s,
        );
        setName("");
      }
    } catch (e) {
      if (active.current)
        setError(e instanceof Error ? e.message : "Could not create VM");
    } finally {
      if (active.current) setSending(false);
    }
  }
  async function resume(job: Job) {
    if (sending || snapshot?.active || snapshot?.creationEnabled === false) return;
    setSending(true);
    setError("");
    try {
      const r = await fetch(
        "/api/managed-vms?retry=" + encodeURIComponent(job.id),
        {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-Dante-VM-Token": snapshot?.csrfToken || "",
          },
          body: JSON.stringify({
            name: job.name,
            cpus: job.cpus,
            memoryMiB: job.memoryMiB,
            registerExpectedMachine: job.registerExpectedMachine,
          }),
        },
      );
      if (!r.ok) throw new Error((await r.text()).trim());
      const next: Job = await r.json();
      setSnapshot((s) =>
        s
          ? {
              ...s,
              active: true,
              jobs: s.jobs.map((j) => (j.id === next.id ? next : j)),
            }
          : s,
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not resume setup");
    } finally {
      setSending(false);
    }
  }
  return (
    <section className="managed-vms">
      <div className="managed-heading">
        <div>
          <p className="managed-eyebrow">DANTE · NICo development lab</p>
          <h1>Managed VMs</h1>
          <p>
            View and manage the VMs in this workspace.
          </p>
        </div>
        <div className="managed-links">
          <a className="managed-link" href="/instance-ssh/">
            Instance SSH ↗
          </a>
          <a className="managed-link" href="/nico-ui/#onboarding">
            Open NICo onboarding ↗
          </a>
        </div>
      </div>
      {(error || pollError) && (
        <div className="managed-error" role="alert">
          {error || pollError}
        </div>
      )}
      {!snapshot ? (
        <p role="status">Loading VM launcher…</p>
      ) : !snapshot.enabled ? (
        <div className="managed-panel">
          VM creation is not configured for this DANTE workspace.
        </div>
      ) : (
        <>
          <ManagedVMInventory enabled={snapshot.powerEnabled} token={snapshot.csrfToken} creationActive={snapshot.active} operations={snapshot.powerOperations} />
          {snapshot.creationEnabled === false && <p className="managed-panel">Host creation is not configured for this workspace.{snapshot.powerEnabled ? " Use the power controls above to manage existing VMs." : ""}</p>}
          <div className="managed-grid">
          {snapshot.creationEnabled !== false && <form className="managed-panel managed-form" onSubmit={create}>
            <h2>Create managed VM</h2>
            <p className="managed-muted">
              Adds one host, one DPU and their two BMCs using the lab's cached
              images. Existing machines keep running.
            </p>
            <label>
              Name
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
                minLength={2}
                maxLength={63}
                pattern="[A-Za-z0-9_-]+"
                placeholder="vm-cpu-02"
                disabled={sending}
              />
            </label>
            <div className="managed-sizing">
              <label>
                Host CPUs
                <select
                  value={cpus}
                  onChange={(e) => setCPUs(Number(e.target.value))}
                  disabled={sending}
                >
                  {[1, 2, 4, 8, 16].map((n) => (
                    <option key={n}>{n}</option>
                  ))}
                </select>
              </label>
              <label>
                Host memory
                <select
                  value={memory}
                  onChange={(e) => setMemory(Number(e.target.value))}
                  disabled={sending}
                >
                  {[4, 8, 16, 32, 64].map((n) => (
                    <option key={n} value={n}>
                      {n} GiB
                    </option>
                  ))}
                </select>
              </label>
            </div>
            <p className="managed-muted">
              The DPU and BMCs use the configured lab profile. Root disks come
              from the prepared images.
            </p>
            <label className="managed-toggle">
              <input
                type="checkbox"
                checked={register}
                onChange={(e) => setRegister(e.target.checked)}
                disabled={sending}
              />
              <span>
                Automatically add to NICo Expected Machines
                <small>
                  DANTE submits the new BMC identity through the REST API, then
                  watches discovery. Credentials stay on the server.
                </small>
              </span>
            </label>
            <button
              className="managed-primary"
              type="submit"
              disabled={sending || snapshot.active || !name.trim()}
            >
              {sending
                ? "Starting…"
                : snapshot.active
                  ? "VM creation in progress"
                  : "Create managed VM"}
            </button>
            {snapshot.active && (
              <p className="managed-muted" role="status">
                One creation runs at a time. You can leave this page and return
                to its progress.
              </p>
            )}
          </form>}
          <div className="managed-jobs">
            <div className="managed-jobs-heading">
              <h2>Creation activity</h2>
              <span className="managed-muted">Updates every 3 seconds</span>
            </div>
            {!snapshot.jobs.length ? (
              <div className="managed-panel managed-empty">
                No VMs have been created here yet. Your first creation will
                appear with live progress.
              </div>
            ) : (
              snapshot.jobs.map((job) => (
                <article className="managed-panel managed-job" key={job.id}>
                  <div className="managed-job-title">
                    <div>
                      <h3>{job.name}</h3>
                      <p className="managed-muted">
                        {job.cpus} CPUs · {job.memoryMiB / 1024} GiB host memory
                      </p>
                    </div>
                    <span className={`managed-badge ${job.status}`}>
                      {job.status === "complete"
                        ? "Complete"
                        : job.status === "failed"
                          ? "Needs attention"
                          : job.stage}
                    </span>
                  </div>
                  <ol className="managed-progress">
                    {phases.map((phase, index) => (
                      <li
                        key={phase}
                        className={
                          index < progress(job)
                            ? "done"
                            : index === progress(job)
                              ? "current"
                              : ""
                        }
                      >
                        <span>{index < progress(job) ? "✓" : index + 1}</span>
                        {phase}
                        {!job.registerExpectedMachine && index > 1
                          ? " · skipped"
                          : ""}
                      </li>
                    ))}
                  </ol>
                  <div className="managed-job-status" role="status">
                    <strong>{job.stage}</strong>
                    <p>{job.message}</p>
                  </div>
                  <div className="managed-job-footer">
                    <span className="managed-muted">
                      Updated {new Date(job.updatedAt).toLocaleTimeString()}
                    </span>
                    {snapshot.creationEnabled !== false && job.status === "failed" &&
                      (!job.registrationAttempted || job.expectedMachineId) && (
                        <button
                          type="button"
                          className="managed-link"
                          disabled={sending || snapshot.active}
                          onClick={() => void resume(job)}
                        >
                          {job.expectedMachineId ? "Resume discovery" : "Resume setup"}
                        </button>
                      )}
                    {job.expectedMachineId && (
                      <a className="managed-link" href="/nico-ui/#onboarding">
                        Watch in NICo ↗
                      </a>
                    )}
                  </div>
                  {(job.hostName || job.expectedMachineId) && (
                    <details>
                      <summary>Machine details</summary>
                      <dl>
                        <dt>VM</dt>
                        <dd>{job.hostName || "Pending"}</dd>
                        <dt>Expected Machine</dt>
                        <dd>{job.expectedMachineId || "Not registered"}</dd>
                        <dt>NICo Machine</dt>
                        <dd>{job.machineId || "Waiting for discovery"}</dd>
                      </dl>
                    </details>
                  )}
                </article>
              ))
            )}
          </div>
        </div>
        </>
      )}
    </section>
  );
}
