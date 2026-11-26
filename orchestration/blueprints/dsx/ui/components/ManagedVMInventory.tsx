// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState } from "react";

type VM = {
  id: string; name: string; stack?: string; role: string; state: string;
  architecture: string; cpus: number; memoryMiB: number; serialNumber?: string;
  machineId?: string; machineStatus?: string; jobId?: string; displayName?: string;
};
type Inventory = { machines: VM[]; observedAt: string; siteId?: string; nicoError?: string };
export type PowerOperation = { machineId: string; name: string; action: string; status: string; message: string; updatedAt: string };
type Controls = { enabled?: boolean; token?: string; creationActive?: boolean; operations?: PowerOperation[] };
const roles: Record<string, string> = { host: "Host", dpu: "DPU", "host-bmc": "Host BMC", "dpu-bmc": "DPU BMC", vm: "VM" };
const actionLabels: Record<string, string> = { start: "Start", stop: "Stop", restart: "Restart", pause: "Pause", resume: "Resume" };
function actions(state: string): string[] {
  if (state === "running") return ["stop", "restart", "pause"];
  if (["frozen", "paused"].includes(state)) return ["resume"];
  if (state === "stopped") return ["start"];
  return [];
}

export default function ManagedVMInventory({ enabled = false, token = "", creationActive = false, operations = [] }: Controls) {
  const [inventory, setInventory] = useState<Inventory | null>(null);
  const [error, setError] = useState("");
  const [role, setRole] = useState("all");
  const [search, setSearch] = useState("");
  const [sending, setSending] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");
  const [submitted, setSubmitted] = useState<PowerOperation | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function refresh() {
      try {
        const response = await fetch("/api/managed-vms/inventory", { cache: "no-store", signal: controller.signal });
        if (!response.ok) throw new Error("VM inventory could not be refreshed. Check the DANTE VM runtime.");
        const data = await response.json();
        if (!Array.isArray(data.machines)) throw new Error("VM inventory response is invalid.");
        if (!controller.signal.aborted) { setInventory(data); setError(""); }
      } catch (e) {
        if (!controller.signal.aborted) setError(e instanceof Error ? e.message : "VM inventory unavailable.");
      } finally {
        if (!controller.signal.aborted) timer = setTimeout(refresh, 10000);
      }
    }
    void refresh();
    return () => { controller.abort(); clearTimeout(timer); };
  }, []);
  const machines = inventory?.machines || [];
  const hosts = machines.filter((m) => m.role === "host");
  const dpus = machines.filter((m) => m.role === "dpu");
  const bmcs = machines.filter((m) => m.role.endsWith("-bmc"));
  const visible = machines.filter((m) => (role === "all" || m.role === role || (role === "bmc" && m.role.endsWith("-bmc"))) &&
    [m.name, m.displayName, m.stack, m.serialNumber, m.machineId].some((v) => v?.toLowerCase().includes(search.toLowerCase())));
  async function changePower(machine: VM, action: string) {
    if (!enabled || !token || sending || creationActive || error) return;
    if (["stop", "restart", "pause"].includes(action) && !window.confirm(`${actionLabels[action]} ${machine.name}?\n\nThis interrupts this VM and any services that depend on it. Its disks will be preserved.`)) return;
    setSending(machine.id); setActionError("");
    try {
      const response = await fetch("/api/managed-vms/actions", {
        method: "POST", headers: { "Content-Type": "application/json", "X-Dante-VM-Token": token },
        body: JSON.stringify({ machineId: machine.id, name: machine.name, action }),
      });
      if (!response.ok) throw new Error((await response.text()).trim());
      setSubmitted(await response.json());
    } catch (e) { setActionError(e instanceof Error ? e.message : "VM power action failed."); }
    finally { setSending(null); }
  }
  function latestOperation(machineId: string) {
    const recorded = operations.find(o => o.machineId === machineId);
    return submitted?.machineId === machineId && (!recorded || submitted.updatedAt > recorded.updatedAt) ? submitted : recorded;
  }
  return <section className="managed-panel managed-inventory" aria-labelledby="managed-inventory-title">
    <div className="managed-jobs-heading">
      <h2 id="managed-inventory-title">VM inventory</h2>
      {inventory && <span className="managed-muted">{error ? "Last successful observation" : "Updated"} {new Date(inventory.observedAt).toLocaleTimeString()}</span>}
    </div>
    <p className="managed-muted">All VMs in this workspace, including those created by deployment workflows or the CLI. NICo Infrastructure counts discovered hosts; this inventory also includes their DPUs, BMCs and undiscovered VMs.</p>
    {error && <div className="managed-error" role="alert">{error}{inventory ? " Showing the last successful observation; current states are unverified." : ""}</div>}
    {inventory?.nicoError && <div className="managed-error" role="alert">{inventory.nicoError} VM runtime states are still shown.</div>}
    {actionError && <div className="managed-error" role="alert">{actionError}</div>}
    {!inventory ? <p role="status">{error ? "Inventory unavailable." : "Loading VM inventory…"}</p> : <>
      <div className="managed-inventory-counts" aria-label="VM inventory counts">
        <span><strong>{machines.length}</strong> VMs</span>
        <span><strong>{hosts.length}</strong> hosts</span>
        <span><strong>{dpus.length}</strong> DPUs</span>
        <span><strong>{bmcs.length}</strong> BMCs</span>
        <span><strong>{inventory.nicoError ? "—" : hosts.filter((m) => m.machineId).length}</strong> NICo hosts</span>
      </div>
      <div className="managed-inventory-filters">
        <label htmlFor="managed-vm-search">Search VMs<input id="managed-vm-search" value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Name, stack, serial or NICo ID" /></label>
        <label htmlFor="managed-vm-role">VM role<select aria-label="VM role" id="managed-vm-role" value={role} onChange={(e) => setRole(e.target.value)}><option value="all">All VMs</option><option value="host">Hosts</option><option value="dpu">DPUs</option><option value="bmc">BMCs</option><option value="vm">Other VMs</option></select></label>
      </div>
      <div className="managed-inventory-scroll">
        <table className="managed-inventory-table" aria-label="Managed VM inventory">
          <thead><tr><th>VM</th><th>Role / stack</th><th>Power</th><th>Resources</th><th>NICo</th><th>{enabled ? "Power actions" : "Source"}</th></tr></thead>
          <tbody>{visible.map((m) => { const operation = latestOperation(m.id); return <tr key={m.id}>
            <td><strong>{m.displayName || m.name}</strong>{m.displayName && <small>{m.name}</small>}{m.serialNumber && <small>{m.serialNumber}</small>}</td>
            <td>{roles[m.role] || "VM"}<small>{m.stack || "No stack"}</small></td>
            <td>{m.state}</td>
            <td>{m.cpus} CPU · {m.memoryMiB / 1024} GiB<small>{m.architecture}</small></td>
            <td>{inventory.nicoError ? "Unknown" : m.machineId ? <a className="managed-link" href={`/nico-ui/#machines/${encodeURIComponent(m.machineId)}`}>{m.machineStatus || "Discovered"} ↗</a> : m.machineStatus || (m.role === "host" ? "Not discovered" : "—")}</td>
            <td>{enabled ? <>
              <div className="managed-vm-actions">{actions(m.state).map(action => <button key={action} type="button" aria-label={`${actionLabels[action]} ${m.name}`} disabled={!token || !!sending || creationActive || !!error || operation?.status === "running"} onClick={() => void changePower(m, action)}>{actionLabels[action]}</button>)}</div>
              {operation && <small role={operation.status === "failed" ? "alert" : "status"}>{actionLabels[operation.action]}: {operation.status === "running" ? "in progress" : operation.status}. {operation.status === "failed" ? operation.message : ""}</small>}
            </> : (m.jobId ? "Created in DANTE" : "Existing VM")}</td>
          </tr>})}</tbody>
        </table>
      </div>
      {!visible.length && <p className="managed-muted">{machines.length ? "No VMs match these filters." : "No VMs are present in this workspace."}</p>}
      <p className="managed-muted">Showing {visible.length} of {machines.length} VMs. Power state and NICo readiness are reported separately.</p>
    </>}
  </section>;
}
