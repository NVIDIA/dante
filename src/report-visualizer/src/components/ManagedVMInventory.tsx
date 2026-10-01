// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState } from "react";

type VM = {
  id: string; name: string; stack?: string; role: string; state: string;
  architecture: string; cpus: number; memoryMiB: number; serialNumber?: string;
  machineId?: string; machineStatus?: string; jobId?: string; displayName?: string;
};
type Inventory = { machines: VM[]; observedAt: string; siteId?: string; nicoError?: string };
const roles: Record<string, string> = { host: "Host", dpu: "DPU", "host-bmc": "Host BMC", "dpu-bmc": "DPU BMC", vm: "VM" };

export default function ManagedVMInventory() {
  const [inventory, setInventory] = useState<Inventory | null>(null);
  const [error, setError] = useState("");
  const [role, setRole] = useState("all");
  const [search, setSearch] = useState("");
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
  return <section className="managed-panel managed-inventory" aria-labelledby="managed-inventory-title">
    <div className="managed-jobs-heading">
      <h2 id="managed-inventory-title">VM inventory</h2>
      {inventory && <span className="managed-muted">{error ? "Last successful observation" : "Updated"} {new Date(inventory.observedAt).toLocaleTimeString()}</span>}
    </div>
    <p className="managed-muted">All VMs in this workspace, including those created by deployment workflows or the CLI. NICo Infrastructure counts discovered hosts; this inventory also includes their DPUs, BMCs and undiscovered VMs.</p>
    {error && <div className="managed-error" role="alert">{error}{inventory ? " Showing the last successful observation; current states are unverified." : ""}</div>}
    {inventory?.nicoError && <div className="managed-error" role="alert">{inventory.nicoError} VM runtime states are still shown.</div>}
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
          <thead><tr><th>VM</th><th>Role / stack</th><th>Power</th><th>Resources</th><th>NICo</th><th>Creation</th></tr></thead>
          <tbody>{visible.map((m) => <tr key={m.id}>
            <td><strong>{m.displayName || m.name}</strong>{m.displayName && <small>{m.name}</small>}{m.serialNumber && <small>{m.serialNumber}</small>}</td>
            <td>{roles[m.role] || "VM"}<small>{m.stack || "No stack"}</small></td>
            <td>{m.state}</td>
            <td>{m.cpus} CPU · {m.memoryMiB / 1024} GiB<small>{m.architecture}</small></td>
            <td>{inventory.nicoError ? "Unknown" : m.machineId ? <a className="managed-link" href={`/nico-ui/#machines/${encodeURIComponent(m.machineId)}`}>{m.machineStatus || "Discovered"} ↗</a> : m.machineStatus || (m.role === "host" ? "Not discovered" : "—")}</td>
            <td>{m.jobId ? "Managed VM launcher" : "Outside this launcher"}</td>
          </tr>)}</tbody>
        </table>
      </div>
      {!visible.length && <p className="managed-muted">{machines.length ? "No VMs match these filters." : "No VMs are present in this workspace."}</p>}
      <p className="managed-muted">Showing {visible.length} of {machines.length} VMs. Power state and NICo readiness are reported separately.</p>
    </>}
  </section>;
}
