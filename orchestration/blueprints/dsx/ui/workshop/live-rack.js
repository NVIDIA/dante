// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
(() => {
  'use strict';
  const roleNames = {
    'management': 'DSX management host', 'mirage-tor': 'Ethernet ToR', 'host-os': 'Host OS',
    'dpu-os': 'BlueField OS', 'host-bmc': 'Host BMC', 'dpu-bmc': 'DPU BMC',
    'nvlink-switch-tray': 'NVLink switch tray', 'power-shelf': 'Power shelf'
  };
  const order = ['mirage-tor','management','host-os','dpu-os','host-bmc','dpu-bmc','nvlink-switch-tray','power-shelf'];
  const rank = component => order.includes(component.role) ? order.indexOf(component.role) : order.length;
  const node = (tag, cls, text) => {
    const el = document.createElement(tag);
    if (cls) el.className = cls;
    if (text != null) el.textContent = text;
    return el;
  };
  function chassisName(group) {
    if (group.parts.some(part => part.role === 'host-os')) return group.key.replace(/[-_]/g, ' ').replace(/^./, c => c.toUpperCase());
    return roleNames[group.parts[0]?.role] || group.label || group.key;
  }
  function groupTopology(model) {
    const groups = new Map();
    const equipmentRows = model.equipment || [];
    const racks = new Set(equipmentRows.map(item => item.rack).filter(Boolean));
    for (const part of model.components || []) {
      const key = part.chassis || part.id;
      if (!groups.has(key)) groups.set(key, {key,parts:[],attachments:[]});
      groups.get(key).parts.push(part);
    }
    for (const group of groups.values()) group.parts.sort((a,b) => rank(a)-rank(b));
    for (const equipment of equipmentRows) {
      if (racks.has(equipment.id)) continue;
      if (groups.has(equipment.id)) groups.get(equipment.id).label = equipment.label;
      else if (equipment.chassis && groups.has(equipment.chassis)) groups.get(equipment.chassis).attachments.push(equipment);
      else groups.set(equipment.id, {key:equipment.id, label:equipment.label, parts:[],attachments:[]});
    }
    return [...groups.values()].sort((a,b) => rank(a.parts[0] || {})-rank(b.parts[0] || {}) || a.key.localeCompare(b.key,undefined,{numeric:true}));
  }
  function modelKey(model) {
    return JSON.stringify([(model.components || []).map(p => [p.id,p.chassis,p.role,p.label]),model.equipment || []]);
  }
  function mount(root, topology, progress, options = {}) {
    const cards = new Map(), groups = new Map();
    let selected = options.chassis, snapshot, timer, request, closed = false, current = topology;
    const summary = node('p','lr-observation');
    summary.setAttribute('role','status');
    const rackTitle = node('h2',null,'Rack front');
    const rack = node('div','lr-rack');
    const nameplate = node('div','lr-nameplate');
    rack.append(nameplate);
    const rackPane = node('div','lr-rack-pane');
    rackPane.append(rackTitle,rack);
    const wiring = node('div','lr-wiring');
    const wiringTitle = node('h2',null,'Component wiring');
    const wiringPane = node('div','lr-wiring-pane');
    wiringPane.append(wiringTitle,wiring);
    const layout = node('div','lr-layout');
    layout.append(rackPane,wiringPane);
    root.append(summary,layout);
    let review;
    if (progress) {
      review = node('input');
      review.type = 'checkbox';
      review.checked = progress.isReviewed();
      review.addEventListener('change', () => progress.review(review.checked));
      const label = node('label','lr-review');
      label.append(review,document.createTextNode('I inspected a component in its shell.'));
      root.append(label);
    }

    function select(key) {
      selected = key;
      for (const [id,group] of groups) {
        group.button.setAttribute('aria-pressed',String(id === key));
        group.section.classList.toggle('lr-selected',id === key);
      }
    }
    function build(model) {
      cards.clear();
      groups.clear();
      nameplate.textContent = [...new Set((model.equipment || []).map(e => e.rack).filter(Boolean))].join(' · ') || 'Workshop rack';
      rack.replaceChildren(nameplate);
      wiring.replaceChildren();
      const chassis = groupTopology(model);
      for (const group of chassis) {
        const title = chassisName(group);
        const button = node('button','lr-tray',title);
        button.type = 'button';
        button.dataset.chassis = group.key;
        button.dataset.kind = group.parts[0]?.role || 'physical';
        const ports = node('span','lr-tray-ports');
        ports.setAttribute('aria-hidden','true');
        if (button.dataset.kind === 'host-os') {
          for (const label of ['Host OS','BlueField DPU','ConnectX NIC','GPU · NVLink']) ports.append(node('small',null,label));
        }
        button.append(ports);
        rack.append(button);
        const section = node('section','lr-group');
        section.dataset.chassis = group.key;
        const heading = node('h3',null,title);
        if (title !== group.key) heading.append(node('small',null,group.key));
        section.append(heading);
        const list = node('div','lr-components');
        for (const part of group.parts) {
          const link = node('a','lr-component');
          link.dataset.component = part.id;
          link.dataset.role = part.role;
          link.target = '_blank';
          link.rel = 'noopener noreferrer';
          const label = node('strong',null,roleNames[part.role] || part.label);
          const state = node('span','lr-state','Loading…');
          const identity = node('code','lr-identity');
          const network = node('div','lr-networks');
          link.append(label,state,identity,network);
          list.append(link);
          cards.set(part.id,{part,link,state,identity,network});
        }
        section.append(list);
        const context = {
          management:'Kubernetes services · NICo Core, RMS, DPF and StratumSIM',
          'host-os':'Compute tray · GPU rear NVLink to the switch tray',
          'nvlink-switch-tray':'NVLink fabric · GPU rear connections',
          'power-shelf':'Rack power · DC busbar'
        }[group.parts[0]?.role];
        if (context || !group.parts.length) section.append(node('p','lr-context',context || 'Physical equipment'));
        for (const item of group.attachments) section.append(node('p','lr-context',item.label || item.id));
        wiring.append(section);
        groups.set(group.key,{button,section});
        button.addEventListener('click',() => {
          select(group.key);
          options.onChassis?.(group.key);
          section.scrollIntoView({block:'nearest',behavior:'instant'});
        });
        section.addEventListener('focusin', () => select(group.key));
      }
      select(groups.has(selected) ? selected : chassis.find(g=>g.parts.some(p=>p.role===(options.role || 'host-os')))?.key || groups.keys().next().value);
    }

    function render(status) {
      const live = status === 'live';
      const observed = snapshot?.observedAt ? new Date(snapshot.observedAt) : null;
      const timestamp = observed && !Number.isNaN(observed.valueOf()) ? observed.toLocaleString() : '';
      const states = new Map((snapshot?.components || []).map(part => [part.id,part]));
      let running = 0, present = 0;
      for (const [id, card] of cards) {
        const part = states.get(id) || card.part;
        const {link,identity,network,state} = card;
        const stale = status === 'stale';
        const valid = live || stale;
        if (valid && ['running','stopped'].includes(part.state)) present++;
        if (valid && part.state === 'running') running++;
        const addresses = valid && (part.interfaces || []).some(intf => intf.addresses?.length);
        const stateName = {loading:'Loading…',unavailable:'Unavailable'}[status] || {
          running:addresses?'Running':'Awaiting address', stopped:'Stopped',absent:'Not present',ambiguous:'Ambiguous',unavailable:'Unavailable'
        }[part.state] || 'Unavailable';
        state.textContent = stale ? 'Stale · '+stateName : stateName;
        link.dataset.state = valid ? part.state || 'unavailable' : status;
        const canExec = live && part.state === 'running' && snapshot?.execEnabled === true;
        if (canExec) {
          link.href = '/api/workshop/exec/terminal?' + new URLSearchParams({deployment:snapshot.deployment,component:id});
          link.setAttribute('aria-label','Open '+(roleNames[part.role] || part.label)+' shell for '+part.chassis+' in a new tab');
        } else {
          link.removeAttribute('href');
          link.removeAttribute('aria-label');
        }
        identity.textContent = valid && part.instance ? [part.project,part.instance].filter(Boolean).join('/') : '';
        const lines = [];
        for (const intf of part.interfaces || []) {
          const peers = intf.peer ? ' → '+intf.peer : '';
          const ips = valid ? (intf.addresses || []).map(a => a.family+' '+a.address+(a.prefix!=null && a.prefix!==''?'/'+a.prefix:'')) : [];
          const row = node('div');
          row.append(node('b',null,intf.name+peers));
          for (const addr of ips) row.append(node('span',null,addr));
          lines.push(row);
        }
        if (part.modeledBmc) lines.push(node('div','lr-modeled','Modeled BMC · '+part.modeledBmc));
        network.replaceChildren(...lines);
      }
      const host = current?.host ? current.host+' · ' : '';
      const details = status === 'loading' ? 'Loading…' : status === 'unavailable' ? 'Unavailable' :
        (live ? 'Live' : 'Stale')+' · '+running+' running / '+present+' present'+(timestamp?' · '+timestamp:'');
      const message = host+details+(live && snapshot.execEnabled !== true ? ' · Container shells disabled' : '');
      if (summary.textContent !== message) summary.textContent = message;
      root.dataset.status = status;
    }
    function schedule() {
      clearTimeout(timer);
      if (!closed && !document.hidden) timer = setTimeout(refresh,5000);
    }
    async function refresh() {
      if (closed || request || document.hidden) return;
      const controller = new AbortController();
      request = controller;
      try {
        const response = await fetch('/api/workshop/containers',{cache:'no-store',signal:controller.signal});
        if (!response.ok) throw Error('Container inventory unavailable');
        const body = await response.json();
        if (closed || request !== controller) return;
        if (!body.deployment || (current?.deployment && body.deployment !== current.deployment) || !Array.isArray(body.components)) throw Error('Deployment changed');
        if (body.status === 'live' || (body.status === 'stale' && body.observedAt)) {
          if (!current || modelKey(current) !== modelKey(body)) build(body);
          current = body;
          snapshot = body;
          render(body.status);
        } else render(snapshot ? 'stale' : 'unavailable');
      } catch {
        if (!closed && request === controller) render(snapshot ? 'stale' : 'unavailable');
      } finally {
        if (request === controller) { request = null; schedule(); }
      }
    }
    function visibility() {
      clearTimeout(timer);
      if (document.hidden) { request?.abort(); request = null; } else refresh();
    }
    if (current) build(current);
    render('loading');
    document.addEventListener('visibilitychange',visibility);
    refresh();
    function close() {
      closed = true;
      clearTimeout(timer);
      request?.abort();
      document.removeEventListener('visibilitychange',visibility);
    }
    if (review) close.refreshProgress = () => { review.checked = progress.isReviewed(); };
    return close;
  }
  window.LiveRack = {mount};
})();
