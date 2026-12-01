// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
(()=>{
/* Curriculum content; course requests use the configured live proxy. */
window.LAB_IDS={site:'f97df110-f4de-492e-8849-4a6af68026b0',tenant:'aaf3cb83-8785-4265-a3bd-61e828f87db8',vpc:'5e28ad7c-5fb7-46d6-a28a-fc0ba6fdc4a3',block:'20d7dd4f-ae43-4245-a9d9-d093296009c4',network:'000bc42b-f946-472e-83d4-ddf7e365e148',type:'41e36058-8403-4086-a9b8-39cb5bc9cb98',os:'eaeb86ee-c435-444e-9e01-8346f67f194b',instance:'497f6eca-6276-4993-bfeb-53cbbbba6f08',machine:'training-host-01',rack:'rack-01'};
// Live identities are shared by reads; absent tenant resources remain rehearsal fixtures.
if(window.DSX_DEPLOYMENT){Object.assign(window.LAB_IDS,{site:window.DSX_DEPLOYMENT.site.id,tenant:window.DSX_DEPLOYMENT.tenantId,machine:window.DSX_DEPLOYMENT.hostIds[0]});}
Object.assign(window.LAB_IDS,{allocation:'a30f2e51-c27b-48e6-9fd3-a1fa3d224601',security:'4bb18b22-5261-4730-ad48-a804bca49702',key:'4bb18b22-5261-4730-ad48-a804bca49703',keyGroup:'4bb18b22-5261-4730-ad48-a804bca49704'});
const I=window.LAB_IDS;
const req=(id,body=null,note='')=>({id,body,note});
window.COURSE_PHASES=[
  {day:0,title:'Discovery, Validation & Ingestion'},
  {day:1,title:'Isolation, Lockdown & Provisioning'}
];
window.LESSONS=[
{
  "id": "install",
  "day": 0,
  "title": "Install the Simulation Lab",
  "type": "LAB INSTALLATION",
  "component": "DSX Simulation Lab build & deployment",
  "learnTitle": "Build DSX Simulation Lab and bring up your lab",
  "goal": "Prepare the StratumSIM rack on the NICo site paired with Mirage. The workshop rack contains three hosts, one BlueField DPU per host, one NVLink switch and one power shelf.",
  "context": "DSX Simulation Lab connects over SSH to the ARM64 target. Both fleets use the same NICo Core, site agent, RMS and DPF installation. One StratumSIM service models the workshop equipment. Its devices share a DSX OS Sim network proxy, a host Scout and a DPU agent. In Infra UI, select the shared site, then use the workshop rack and machine IDs for the exercises.",
  "steps": [
    [
      "Get the source",
      "Use the instructor-approved DSX Simulation Lab checkout and revision. Check the operator tools and target prerequisites before building."
    ],
    [
      "Build DSX Simulation Lab",
      "Build the DSX blueprint runner and verify that the container exposes the DSX Simulation Lab command-line interface."
    ],
    [
      "Prepare a workspace",
      "Copy the factory workspace and workshop-equipment.yaml. Select workshop-rack-1, the GB200 hardware family and matching rack profile settings for three hosts, one switch and one shelf. Configure pinned compatible images, charts and authentication."
    ],
    [
      "Run the deployment",
      "Run workshop-start to prepare the Expected Rack on the shared site. Publish the configured Visualizer port on host loopback. The fleet connector waits for the Day 0 device declarations and verifies DPF ingestion during enrollment."
    ],
    [
      "Verify readiness",
      "Inspect the terminal report, service health and host/DPU inventory. Save the report directory and source/image identities before moving on."
    ]
  ],
  "ops": [],
  "commands": [
    {
      "id": "install-source",
      "label": "Get DSX Simulation Lab source",
      "description": "Use the instructor-approved DSX Simulation Lab checkout and revision. Verify Git, Docker/Buildx, Python, SSH and the dedicated ARM64 target. Follow the simulator factory guide for the existing NICo platform, storage, charts, trust and pinned component image requirements.",
      "check": "Record the approved source revision and confirm the dedicated target satisfies the simulator factory prerequisites.",
      "source": "orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md"
    },
    {
      "id": "install-build",
      "label": "Build the DSX Simulation Lab image",
      "description": "Build the DSX blueprint runner to package the DSX Simulation Lab runner and tools. The workshop consumes pinned NICo, RMS and StratumSIM images on its ARM64 target. Verify that the built runner starts and shows CLI help.",
      "check": "The image build exits successfully and docker run --help shows the DSX Simulation Lab CLI.",
      "source": "README.md · Quickstart"
    },
    {
      "id": "install-workspace",
      "label": "Prepare the StratumSIM workspace",
      "description": "Copy workshop.yaml and workshop-equipment.yaml into a private workspace. Select workshop-rack-1 and the three-host workshop profile. Configure SSH, REST authentication and the site UUID paired to the existing NICo Core. Credentials stay in private operator configuration.",
      "check": "The private workspace contains dante.yaml and the equipment source, with matching rack settings and the UUID of the DPF-enabled workshop site.",
      "source": "orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md · Reduced workshop rack"
    },
    {
      "id": "install-run",
      "label": "Run the deployment",
      "description": "Run the workshop-start workflow from the built DSX Simulation Lab container. Mount the workspace and SSH key, and publish the configured Visualizer port on host loopback. The workflow checks the existing site and its Core pairing, registers the Expected Rack Group and imports the Expected Rack. Create the device declarations in Day 0. Matching declarations then unlock host/DPU discovery. Keep block_on_exit: always and the Visualizer enabled.",
      "check": "The Visualizer opens on the selected port and the Expected Rack appears on the shared NICo site.",
      "source": "orchestration/blueprints/dsx/examples/nico-simulator-factory/workshop.yaml"
    },
    {
      "id": "install-verify",
      "label": "Verify the running lab",
      "description": "Inspect the selected rack and site service health. After creating the Day 0 Expected devices, read the terminal deployment report. Verify three host/DPU pairs, six BMC endpoints for those pairs, one switch BMC and one power-shelf BMC. Check discovered identities and agent registration separately from Ready capacity, provisioning and tenant networking. A running container or HTTP 200 alone is insufficient.",
      "check": "Record setup service health now. After the Day 0 declarations, record the terminal result and observed inventory for three host/DPU pairs, one switch and one power shelf. State any readiness limitations.",
      "source": "orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md · Runtime and limits"
    }
  ],
  "boundary": "The browser records your installation checklist. Confirm command results, terminal reports and live health in your own lab.",
  "deliverable": "A built DSX Simulation Lab image, a reviewed workspace, a running Visualizer and a verified lab ready for the hardware steps.",
  "topics": [
    {
      "title": "Where the work runs",
      "body": "The operator workstation builds and starts the DSX Simulation Lab controller. DSX Simulation Lab connects to the ARM64 target to build and deploy the lab stack. Spark can act as both operator and target; use its real SSH hostname rather than 127.0.0.1 inside a bridge-network container."
    },
    {
      "title": "Repeatability and resume",
      "body": "Keep the private workspace, exact image identities, selected dataset, run reports and course resource IDs. An interrupted request may have changed state: inspect live resources before retrying. Record lesson resource IDs by rack and use them for scoped cleanup before replay."
    },
    {
      "title": "Hardware and component prerequisites",
      "body": "Follow orchestration/blueprints/dsx/examples/nico-simulator-factory/README.md. Use architecture-compatible artifacts, the existing NICo and RMS services, and the workshop-provided GB200 host/DPU fixture. DPF must be enabled at the NICo site and on every Expected Machine. Keep VM lifecycle disabled; this workshop uses StratumSIM."
    }
  ]
},
  {
  "id": "setup",
  "day": 0,
  "title": "Inspect Sites & Hardware Inventory",
  "type": "ENVIRONMENT",
  "component": "Site",
  "goal": "Confirm the prepared site and hardware inventory before the live demonstration.",
  "context": "Select the workshop rack on the shared NICo site. The rack contains three hosts with one attached BlueField DPU each, one NVLink switch and one power shelf. Verify all eight BMC endpoints and the selected site before changing inventory. Provider administration supplies inventory and capacity; tenant administration consumes allocated resources. DPF handles ingestion. Identify the three workshop hosts by their chassis serial numbers in site inventory.",
  "steps": [
    [
      "Discover",
      "Read the registered site and Site Explorer endpoints. Confirm three host/DPU pairs, one switch and one power shelf: eight separate BMC endpoints."
    ],
    [
      "Configure",
      "Use the prepared test-org provider and tenant identities and the site ID shown in the workbench. Do not rebuild the stack during this step."
    ],
    [
      "Register",
      "Compare the three Expected Machines with the selected simulator identities. Each declares one attached DPU, isDpfEnabled: true and the workshop rack association. After reset, replay their declarations rather than reusing historical IDs."
    ],
    [
      "Verify",
      "Require a terminal DSX Simulation Lab report, healthy services, authenticated DSX Services reads, and backend probes. Dry-run output and a running cursor are insufficient."
    ]
  ],
  "ops": [
    {
      "id": "get-all-site",
      "body": null,
      "note": ""
    },
    {
      "id": "get-all-site-explorer-endpoint",
      "body": null,
      "note": ""
    }
  ],
  "boundary": "StratumSIM supplies simulated hardware and host/DPU agents. Verify every live API outcome and resulting state; guest OS boot and application execution require separate evidence.",
  "deliverable": "A confirmed StratumSIM workshop rack on the shared NICo site, three host/DPU associations, one switch, one power shelf and eight BMC endpoints.",
  "topics": [
    {
      "title": "Scope the request",
      "body": "Record the provider organization, tenant organization, tenant UUID and site UUID. Use the provider role for machine/type associations and allocations; use the appropriate tenant role for tenant VPCs and instances. Check the operation’s caller-role notes in the workbench."
    }
  ]
},
  {
    "id": "host",
    "day": 0,
    "title": "Ingest Compute Hosts",
    "type": "HARDWARE",
    "component": "Compute host",
    "goal": "Ingest a compute host: declare its identity, discover its BMC, validate the hardware and confirm readiness.",
    "learnTitle": "Ingest a host into DSX Services",
    "context": "Start with an intended host identity and finish with discovered, validated inventory and a readiness decision. DSX Services own the Expected Machine declaration, Site Explorer discovery and the managed-host lifecycle. NVIDIA Infra Controller is the control plane labeled DSX Services in the workshop UI and owns this lifecycle. RMS is a separate gRPC service used for selected rack hardware operations and slot/tray enrichment where configured; it does not replace host discovery or ingestion. Ingestion also requires working first-contact BMC credentials and the site trust policy. This StratumSIM workshop requires DPF-managed ingestion: enable DPF in NICo and set isDpfEnabled: true on every host. DPF provisioning and DPU enrollment must complete before readiness is accepted. On a fresh run, submit all three host declarations and the switch and power-shelf declarations before waiting for ingestion: the connector validates the complete fixture. Then return here for discovered-host and health checks. The next step covers DPU pairing and interfaces.",
    "steps": [
      ["Declare expected host", "Confirm the selected site, management connectivity and securely prepared credentials. Inspect existing declarations, then register the intended host BMC MAC, chassis serial and supported placement/lifecycle settings. This is WISB: What It Should Be."],
      ["Discover BMC", "Inspect Site Explorer endpoints. Check DHCP/relay connectivity, Redfish access, BMC identity and exploration errors. Reconcile the discovered chassis with the declaration before continuing."],
      ["Inspect hardware", "Read the Machine inventory and record its returned ID. Check actual CPU architecture, memory, NICs, storage and any reported GPUs. These observations are WIRI: What It Really Is."],
      ["Track ingestion", "Observe current status and status history through initialization and discovery. Host firmware/boot settings and the Scout discovery environment participate. Confirm that DPF handled ingestion; a true Expected Machine flag alone is insufficient. In this lab, DPU pairing and initialization can also block progress; use the next step for their details."],
      ["Validate hardware", "Review reported inventory/SKU validation and health evidence. The captured Host 1 health-report GET returned 403; resolve the missing evidence rather than treating that denial as a passed check. Other hosts require their own observations."],
      ["Confirm Ready", "Confirm identity, capabilities, required validation, health evidence and the reported Ready state. Record an admit/withhold decision. Tenant capacity allocation, tenant OS boot and application readiness are covered later."]
    ],
    "ops": [
      {
        "id": "get-all-site-explorer-endpoint",
        "body": null,
        "note": ""
      },
      {
        "id": "create-expected-machine",
        "body": {
          "siteId": I.site,
          "bmcMacAddress": "02:00:00:00:10:01",
          "chassisSerialNumber": "LAB-HOST-01",
          "manufacturer": "NVIDIA",
          "isDpfEnabled": true
        },
        "note": "Synthetic new-host identity. For actual ingestion, securely supply first-contact BMC credentials or the configured credential source and trust policy; this example omits secrets. Reuse existing lab declarations rather than creating duplicates."
      },
      {
        "id": "get-all-machine",
        "body": null,
        "note": ""
      },
      {
        "id": "get-all-machine-health-report",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "Physical Scout validation, TPM, secure boot, erasure, GPU kernels, and benchmark results cannot be certified by these browser exercises.",
    "deliverable": "A host ingestion record: expected/discovered identity, machine ID, lifecycle observations, validation and health evidence, and an admit/withhold decision.",
    "topics": [
      {
        "title": "Architecture and capacity come from inventory",
        "body": "ARM64 Linux and 8 GB are this lab’s examples, not a requirement for every NVIDIA Infra Controller host or a production DGX compute-tray specification. Match the OS artifacts and Instance Type to the discovered CPU architecture, memory and supported SKU."
      },
      {
        "title": "Hand off a ready host to tenant capacity",
        "body": "A Machine is discovered hardware. An Instance Type is a named compute offering, such as an ARM64 host with 8 GB RAM. A machine/type association makes a matching host eligible for that offering; a tenant allocation then grants capacity. Declare these in “Define Instance Types & Allocate Tenant Capacity”."
      }
    ]
  },
  {
    "id": "dpu",
    "day": 0,
    "title": "Inspect BlueField DPUs & Network Interfaces",
    "type": "HARDWARE",
    "component": "BlueField DPU",
    "goal": "Inspect the host-to-DPU association, reported state and network interfaces.",
    "context": "This step reads discovered DPUs and their host associations, reported state, health and interfaces. DSX Services and the configured backend/DPF workflow own provisioning. The requests here observe configuration and do not change DPU or host NIC settings.",
    "steps": [
      [
        "Discover",
        "List DPU machines for the site. Retrieve the host-associated DPU view for detailed network configuration."
      ],
      [
        "Inspect configuration",
        "Inspect reported MAC addresses, interfaces and DPU network configuration. Distinguish BMC and DPU OS management from Port0 and Port1 data ports, and compare the host association with inventory."
      ],
      [
        "Track provisioning",
        "Read the associated DPU’s state, agent version and software components to follow the configured backend’s provisioning results. These requests observe progress and do not start DPF deployment."
      ],
      [
        "Check reported state",
        "Confirm host-to-DPU identity, reported health and network configuration. Record missing or unready observations. Tenant isolation is tested later with instance traffic on an executable backend."
      ]
    ],
    "ops": [
      {
        "id": "get-all-dpu-machines",
        "body": null,
        "note": ""
      },
      {
        "id": "get-dpu-machines",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "The DPU list intentionally omits network configuration. Use the associated DPU/detail view. Simulated isolation policy is not proof of physical offload or packet isolation.",
    "deliverable": "A host/DPU relationship record, reported health and state observations, and a network interface map.",
    "topics": [
      {
        "title": "Physical port, physical function and virtual function",
        "body": "Port0/Port1 are cable-facing data ports. A physical function (PF) is a PCIe networking function; a virtual function (VF) is a function exposed through virtualization. An Instance interface attaches a logical network through the supported physical or virtual function. A VPC is not permanently equivalent to Port0 or Port1.",
        "code": "interfaces: [{ vpcPrefixId: \"<returned-prefix-id>\", isPhysical: true }]\n\n// A supported VF attachment also needs its virtualFunctionId."
      },
      {
        "title": "DPU extension services",
        "body": "A DPU extension service describes software delivered to the DPU. An instance can reference service deployments in dpuExtensionServiceDeployments. The deployment reconciles through the supported DPU workflow; application health still needs its own check. This is an optional integration topic."
      }
    ]
  },
  {
    "id": "switch",
    "day": 0,
    "title": "Ingest NVLink Switches",
    "type": "HARDWARE",
    "component": "Switch tray",
    "goal": "Connect switch identity and rack topology to the resources your cloud can offer.",
    "context": "An Expected Switch is your declaration of which switch should be present: its BMC identity, serial number and release-specific NVOS management-interface declarations. This does not establish an Ethernet switch configuration API. Ethernet tenant networking belongs in the VPC exercise; NVLink topology needs a supported rack profile and backend. The pinned lab API requires nvosInterfaces with at least one entry; nvosMacAddresses is deprecated and ignored. Use a release-matched schema before a live declaration, and read the switch serial from BMC discovery rather than substituting the NVOS system serial.",
    "steps": [
      [
        "Discover",
        "Inspect explored BMC endpoints and the selected dataset. Identify NVSwitch versus Ethernet equipment and each control-plane owner."
      ],
      [
        "Configure",
        "Prepare expected switch identity and rack placement. Obtain the supported rack profile and component manufacturers from the selected backend dataset."
      ],
      [
        "Register",
        "Create the Expected Switch. Rack profile membership and lifecycle still need to reconcile through the selected workflow."
      ],
      [
        "Verify",
        "Read expected switches and rack detail/task results. Confirm associations and supported topology. Use RMS/backend evidence for firmware and switch operations."
      ]
    ],
    "ops": [
      {
        "id": "get-all-site-explorer-endpoint",
        "body": null,
        "note": ""
      },
      {
        "id": "create-expected-switch",
        "body": {
          "siteId": I.site,
          "bmcMacAddress": "02:00:00:00:20:01",
          "switchSerialNumber": "LAB-SWITCH-01",
          "nvosInterfaces": [{"macAddress": "02:00:00:00:21:01", "isPrimary": true}],
          "manufacturer": "NVIDIA",
          "rackId": I.rack
        },
        "note": ""
      },
      {
        "id": "get-all-expected-switch",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "Generic Ethernet switch onboarding, NVLink partition performance, RDMA bandwidth and firmware changes are capability-gated extensions. No invented switch configuration endpoint is supplied.",
    "deliverable": "A switch identity map showing NVLink versus Ethernet responsibilities.",
    "topics": [
      {
        "title": "Fabric identifiers and tenant networks",
        "body": "A physical Ethernet fabric carries logical tenant networks. Where the selected network model uses a VNI (Virtual Network Identifier), the VNI identifies that virtual network in the fabric. VLAN tags, VNIs and VPC IDs describe different layers; use the site’s actual network configuration."
      },
      {
        "title": "InfiniBand partitions",
        "body": "An InfiniBand partition provides a logical membership boundary on an InfiniBand fabric. Supported instances reference partitions through infinibandInterfaces. Teach its membership and reachability separately from Ethernet networking."
      },
      {
        "title": "NVLink logical partitions",
        "body": "An NVLink logical partition groups supported GPU-fabric resources. nvLinkInterfaces reference the partition and device instance. NVLink partitions, InfiniBand partitions and VPCs use different fabrics and should be drawn as separate relationships."
      }
    ]
  },
  {
    "id": "power",
    "day": 0,
    "title": "Ingest Power Shelves & Control Rack Power",
    "type": "HARDWARE",
    "component": "Power shelf",
    "goal": "Register power-shelf intent while keeping operational power controls separate from facilities simulation.",
    "context": "An Expected Power Shelf record declares which shelf should be present and where. DSX Services expose this intended inventory and separate rack power operations. RMS participates in rack-level operations. Busbars, backup power and cooling shown in conceptual diagrams need explicit backend evidence; this curriculum does not invent DSX Services cooling or UPS CRUD APIs.",
    "steps": [
      [
        "Discover",
        "Identify power shelves in the selected dataset and their BMC and rack relationships. Inventory busbars, backup power and cooling as capability questions."
      ],
      [
        "Configure",
        "Declare shelf serial, BMC MAC, manufacturer, and rack placement. Keep electrical limits and thermal models outside this browser exercise."
      ],
      [
        "Register",
        "Create the Expected Power Shelf. Credentials must be supplied securely in the real deployment; none are collected by this page."
      ],
      [
        "Verify",
        "Read expected shelf inventory and rack validation. For a power operation, record acceptance, task completion and subsequent observed state separately."
      ]
    ],
    "ops": [
      {
        "id": "create-expected-power-shelf",
        "body": {
          "siteId": I.site,
          "bmcMacAddress": "02:00:00:00:30:01",
          "shelfSerialNumber": "LAB-SHELF-01",
          "manufacturer": "LiteOn",
          "rackId": I.rack
        },
        "note": ""
      },
      {
        "id": "get-all-expected-power-shelf",
        "body": null,
        "note": ""
      },
      {
        "id": "power-control-rack",
        "body": {
          "siteId": I.site,
          "state": "on"
        },
        "note": "Browser rehearsal only. Real power changes require dedicated-lab authorization and capability verification."
      }
    ],
    "boundary": "No electrical safety, power efficiency, battery behavior, liquid cooling or thermal performance conclusions follow from simulated power-state changes.",
    "deliverable": "A shelf identity record and a facilities capability/gap table.",
    "topics": [{"title": "NICo tasks and RMS jobs are different", "body": "The course REST requests target NVIDIA Infra Controller; RMS exposes gRPC hardware operations behind it. Inspect the returned NICo task identifiers and observed component state. At the RMS interface, power RPCs are synchronous and include operation/per-node results; firmware updates and switch-image installs return jobs to poll. A successful gRPC transport alone does not prove every node succeeded."}]
  },
  {
    "id": "rack",
    "day": 0,
    "title": "Validate Infrastructure Inventory",
    "type": "VALIDATION",
    "component": "Infrastructure validation",
    "learnTitle": "Check infrastructure with validation APIs",
    "goal": "Use site and rack validation APIs to identify inventory differences and inspect outstanding infrastructure tasks.",
    "context": "Earlier steps onboarded the individual components. This step uses a distinct set of read-only API calls to compare expected and discovered infrastructure, inspect a registered rack, and review its task results. The guided sequence covers site-wide validation, rack-specific differences and task inspection rather than registering the components again.",
    "steps": [
      [
        "Find registered racks",
        "List the racks at the selected site and retain their returned rack IDs. Use the id from the selected discovery result exactly as returned."
      ],
      [
        "Validate the site",
        "Call site-wide validation. Inspect missingCount, unexpectedCount, mismatchCount, matchCount and the detailed diffs. HTTP 200 means the report was returned; it does not mean the infrastructure matched."
      ],
      [
        "Inspect rack differences",
        "For a returned rack ID, read its components and request its validation report. Locate each missing, unexpected or mismatched component and its differing identity or placement fields. If no racks were returned, retain the site-wide findings and leave the rack-specific checks unverified."
      ],
      [
        "Review tasks and decide",
        "Read rack tasks and inspect their actual states and results. Pending or Running work requires further observation with a deadline. An empty task list does not prove successful bringup. Record the remaining differences and a ready/withhold decision using the evidence from this step and earlier component checks."
      ]
    ],
    "ops": [
      {
        "id": "get-all-rack",
        "body": null,
        "note": "Use the returned discovered rack ID for subsequent detail, validation and task reads."
      },
      {
        "id": "validate-racks",
        "body": null,
        "note": "Inspect the report counts and diffs even when the HTTP request succeeds. This site-wide call does not require inventing or registering a rack."
      },
      {
        "id": "get-rack",
        "body": null,
        "note": "Requires a real rack ID returned by discovery and its owning siteId. Skip this live read if no registered rack exists."
      },
      {
        "id": "validate-rack",
        "body": null,
        "note": "Read missing, unexpected and mismatched component details for the selected registered rack."
      },
      {
        "id": "get-rack-tasks",
        "body": null,
        "note": "Read task states and results; request includeReport=true only when a detailed task report is needed."
      }
    ],
    "boundary": "These read-only reports establish inventory comparisons and task observations. Confirm their coverage and use earlier health evidence; an empty diff or task list alone does not establish infrastructure or application readiness. Rack-specific reads require a discovered rack ID.",
    "deliverable": "A site validation report, rack-specific differences and task observations where available, and an evidence-backed ready/withhold decision.",
    "topics": [
      {
        "title": "Which API calls are new here?",
        "body": "The earlier guided component steps do not call get-all-rack, validate-racks, get-rack, validate-rack or get-rack-tasks. These calls inspect site/rack validation and task evidence; component creation and power actions stay in their own steps."
      }
    ]
  },
  {
    "id": "foundation",
    "day": 1,
    "title": "Map Your Platform to DSX Services",
    "type": "FOUNDATION",
    "component": "Platform integration",
    "learnTitle": "Connect a service request to your rack",
    "goal": "Connect your Platform to the available rack infrastructure through DSX Services.",
    "context": "Your site and DSX Services are already running, and the three host/DPU pairs are available through DSX Services. Rack 1 is their simulated layout. Begin with a user request, such as a compute worker for an application. Map that request to a tenant, compute capacity, a network and an operating system. Your platform owns the user experience and application readiness; DSX Services manage the infrastructure lifecycle. Your Platform maps each customer request to its tenant UUID. The organization name selects API scope, and the Tenant Account connects that tenant to an infrastructure provider. Store request-to-resource mappings in the Platform Database.",
    "steps": [
      [
        "Discover",
        "Inspect the available racks and machines. Identify the site, host capabilities, current health and capacity your platform can offer."
      ],
      [
        "Configure",
        "Define the service your user needs: CPU and memory, GPU requirements if applicable, an OS image and network connectivity. Map those requirements to the infrastructure available at the site."
      ],
      [
        "Register",
        "Associate the request with the correct tenant and organization. Keep the platform request ID and the DSX Services resource IDs together so your platform can track, update and release the resources."
      ],
      [
        "Verify",
        "Check infrastructure readiness, then test guest connectivity, runtime health and the application endpoint. Show the service as ready only when the checks relevant to that service pass."
      ]
    ],
    "ops": [
      {
        "id": "get-current-infrastructure-provider",
        "body": null,
        "note": ""
      },
      {
        "id": "get-current-tenant",
        "body": null,
        "note": ""
      },
      {
        "id": "get-all-machine",
        "body": null,
        "note": ""
      },
      {
        "id": "get-all-rack",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "A successful infrastructure request is one step toward a usable service. Your platform also checks connectivity, runtime health and the application endpoint before offering the service to its user.",
    "deliverable": "A service-to-infrastructure map: user request → tenant → compute → network → OS → ready service.",
    "topics": [
      {
        "title": "Your Platform, organizations and tenants",
        "body": "Your Platform receives customer requests and resolves the tenant that owns each request. Store platform request ID → tenant UUID and returned resource IDs in the Platform Database. An organization name scopes the API URL; it is not the tenant UUID. The provider/tenant relationship is a Tenant Account. Provider and tenant may share an organization in a developer lab but retain distinct roles."
      },
      {
        "title": "Track a request through cleanup",
        "body": "Keep your platform request ID, tenant, site and returned resource IDs together. On a timeout, inspect existing resources before retrying creation. Release only resources recorded as owned by this request.",
        "code": "platformRequestId → tenantId → allocationId / vpcId / instanceId → application endpoint"
      }
    ]
  },
  {
    "id": "capacity",
    "day": 1,
    "title": "Define Instance Types & Allocate Tenant Capacity",
    "type": "LOGICAL RESOURCES",
    "component": "Tenant capacity",
    "learnTitle": "Turn available hosts into a tenant offering",
    "goal": "Connect a tenant to compute capacity and IP address space at the selected site.",
    "context": "Start with the provider/tenant relationship. Declare an Instance Type that matches discovered hosts, associate eligible Machines, then create separate Reserved allocations for compute and IP space. Each allocation accepts exactly one constraint. The source IP Block belongs to the provider; the returned derived block is the tenant’s address space.",
    "steps": [
      [
        "Discover",
        "Read the Tenant Account and eligible machines. Reuse an existing account; establish a new relationship through the account API only when needed. Record provider organization, tenant UUID and site UUID."
      ],
      [
        "Configure",
        "Name an ARM64 compute offering and describe its required capabilities. Choose the number of machines and the size of the tenant IP prefix."
      ],
      [
        "Register",
        "Create the Instance Type and associate matching machines. Create a compute Allocation with one Reserved InstanceType constraint, then select IP address space and send a second Allocation with one Reserved IPBlock constraint. Save both returned allocation IDs."
      ],
      [
        "Verify",
        "Read both allocations until Registered, then read the derived tenant IP Block. Confirm site, ownership and available capacity before declaring a VPC."
      ]
    ],
    "ops": [
      {
        "id": "get-all-tenant-account",
        "body": null,
        "note": ""
      },
      {
        "id": "get-all-machine",
        "body": null,
        "note": ""
      },
      {
        "id": "create-instance-type",
        "body": {
          "name": "workshop-arm64-8gb",
          "siteId": I.site,
          "controllerMachineType": "aarch64",
          "machineCapabilities": [
            {
              "type": "CPU",
              "name": "Cortex-X925",
              "count": 1
            },
            {
              "type": "Memory",
              "name": "RAM",
              "capacity": "8192 MB",
              "count": 1
            }
          ]
        },
        "note": ""
      },
      {
        "id": "create-instance-type-machine-association",
        "body": {
          "machineIds": [
            I.machine
          ]
        },
        "note": "Associate only authorized, eligible hosts. The single-host path uses one; the Day 2 east-west exercise needs three matching hosts. The live CRUD reference requires explicit host selection."
      },
      {
        "id": "create-allocation",
        "body": {
          "name": "workshop-compute-capacity",
          "tenantId": I.tenant,
          "siteId": I.site,
          "allocationConstraints": [
            {
              "resourceType": "InstanceType",
              "resourceTypeId": I.type,
              "constraintType": "Reserved",
              "constraintValue": 1
            }
          ]
        },
        "note": "This example reserves one machine. For the Day 2 east-west exercise, reserve InstanceType capacity of 3 after checking availability. Keep the IPBlock constraint as a prefix length. Send this compute request, then choose IP address space in the workbench and send a second allocation. Each request has one constraint. Verify free space before requesting the example /26 and keep both returned allocation IDs."
      },
      {
        "id": "get-allocation",
        "body": null,
        "note": ""
      },
      {
        "id": "get-all-ipblock",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "An allocation grants capacity and address space. Instance creation, OS boot and application readiness are later steps.",
    "deliverable": "A tenant → site → instance type → eligible host → allocation map, with the tenant-owned IP Block ID.",
    "topics": [
      {
        "title": "Compute count versus IP prefix length",
        "body": "An InstanceType allocation constraint reserves a number of machines. An IPBlock allocation constraint requests a prefix length, such as /26. These values have different units. A smaller IPv4 prefix length describes a larger address range."
      },
      {
        "title": "Who performs each operation",
        "body": "The provider defines offerings, associates machines and allocates capacity. The tenant consumes its assigned capacity. Your Platform stores customer/tenant mappings and returned allocation IDs in the Platform Database. A Tenant Account, an Allocation and an Instance are separate resources."
      }
    ]
  },
  {
    "id": "network",
    "day": 1,
    "title": "Create Tenant VPCs & Networks",
    "type": "INTEGRATION",
    "component": "Tenant network",
    "goal": "Declare a tenant VPC, its network and security policy, then plan how instances attach.",
    "context": "A VPC (Virtual Private Cloud) is a site-scoped tenant network resource. Ethernet Virtualizer is the workshop default and uses Subnets. FNN is an alternative requiring backend support and uses VPC Prefixes; Flat uses autoNetwork: true on eligible zero-DPU/NIC-mode hosts with operator-prepared HostInband segments. It is an alternative outside the three managed-DPU host baseline. CIDR describes an address range, an IP Block supplies that range, and an instance interface receives the actual IP/MAC addresses. The browser models these request families; its Ready responses do not certify that a selected live simulator implements that network model.",
    "steps": [
      [
        "Discover",
        "Read tenant-owned IP Blocks and site networking capabilities. Select the tenant-derived block from the allocation step, then use Ethernet Virtualizer for this workshop. FNN and Flat are alternatives requiring backend support."
      ],
      [
        "Configure",
        "Plan CIDR size, routing/gateway behavior and permitted application traffic. A Network Security Group declares traffic rules by direction, protocol, address prefix and port."
      ],
      [
        "Register",
        "Create the security group and VPC. Read the VPC until Ready, then create its VPC Prefix for FNN or Subnet for Ethernet Virtualizer. Keep the returned IDs."
      ],
      [
        "Verify",
        "Read the network resource and prepare the instance interface attachment. After instance creation, inspect assigned IP/MAC addresses and test allowed and denied traffic."
      ]
    ],
    "ops": [
      {
        "id": "get-all-ipblock",
        "body": null,
        "note": ""
      },
      {
        "id": "create-network-security-group",
        "body": {
          "name": "workshop-app-policy",
          "siteId": I.site,
          "statefulEgress": false,
          "rules": [
            {
              "name": "allow-http-ingress-request",
              "direction": "INGRESS",
              "protocol": "TCP",
              "action": "PERMIT",
              "priority": 100,
              "sourcePrefix": "10.123.0.0/26",
              "destinationPrefix": "10.123.0.0/26",
              "destinationPortRange": "8080"
            },
            {
              "name": "allow-http-egress-request",
              "direction": "EGRESS",
              "protocol": "TCP",
              "action": "PERMIT",
              "priority": 110,
              "sourcePrefix": "10.123.0.0/26",
              "destinationPrefix": "10.123.0.0/26",
              "destinationPortRange": "8080"
            },
            {
              "name": "allow-http-egress-reply",
              "direction": "EGRESS",
              "protocol": "TCP",
              "action": "PERMIT",
              "priority": 120,
              "sourcePrefix": "10.123.0.0/26",
              "destinationPrefix": "10.123.0.0/26",
              "sourcePortRange": "8080"
            },
            {
              "name": "allow-http-ingress-reply",
              "direction": "INGRESS",
              "protocol": "TCP",
              "action": "PERMIT",
              "priority": 130,
              "sourcePrefix": "10.123.0.0/26",
              "destinationPrefix": "10.123.0.0/26",
              "sourcePortRange": "8080"
            }
          ]
        },
        "note": "Stateless HTTP example within one VPC: permit requests to TCP/8080 and replies from TCP/8080 in both directions. Replace the CIDRs and port with the allocated values. These rules do not track connections. Add scoped rules for required DSX services and external destinations before testing those paths."
      },
      {
        "id": "create-vpc",
        "body": {
          "name": "workshop-vpc",
          "siteId": I.site,
          "networkVirtualizationType": "ETHERNET_VIRTUALIZER",
          "networkSecurityGroupId": I.security
        },
        "note": ""
      },
      {
        "id": "get-vpc",
        "body": null,
        "note": ""
      },
      {
        "id": "create-subnet",
        "body": {
          "name": "workshop-subnet",
          "vpcId": I.vpc,
          "ipv4BlockId": I.block,
          "prefixLength": 28
        },
        "note": ""
      },
      {
        "id": "get-subnet",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "Network declarations describe intended configuration. Verify actual routing, policy enforcement and application traffic after an instance is attached.",
    "deliverable": "A VPC → prefix/subnet → interface plan, tenant CIDR and a permitted/denied traffic matrix.",
    "learnTitle": "Declare a VPC and its address space",
    "topics": [
      {
        "title": "Choose the matching network construct",
        "body": "FNN: create a VPC Prefix and attach using vpcPrefixId. Ethernet Virtualizer: create a Subnet and attach using subnetId. Flat: use autoNetwork: true, omit interfaces and secondaryVpcIds, and select an eligible zero-DPU/NIC-mode host whose HostInband segments have no conflicting VPC binding. Shared HostInband segments may be unbound; an existing binding must match the requested Flat VPC. A managed-DPU host cannot use this path. The operator must arrange underlay routing and isolation; storing a security-group association does not program DPU ACLs for Flat. The model selector in the cloud diagram shows how the attachment changes."
      },
      {
        "title": "Address assignment and interface identity",
        "body": "An interface reports macAddress and ipAddresses after provisioning. IP addresses are interface attributes, not standalone IP-address CRUD objects. An explicit requested address is supported only for the compatible VPC Prefix attachment; otherwise inspect the addresses assigned by the controller."
      },
      {
        "title": "Routing, gateways, DNS and DHCP",
        "body": "Routing profiles govern reachability and exports/imports. Subnet detail can report gateway addresses. DHCP supplies supported address/boot configuration, while DNS resolves names. Record which services the lab or your platform owns; these are not automatically separate DSX Services CRUD resources."
      },
      {
        "title": "VPC peering",
        "body": "Peering is an optional connection between VPCs. Explain the participating VPCs, authorization and routing policy before testing connectivity. Peering is separate from creating a VPC or allowing traffic through a security group."
      }
    ]
  },
  {
    "id": "boot",
    "day": 1,
    "title": "Register OS Definitions & SSH Key Groups",
    "type": "LOGICAL RESOURCES",
    "component": "OS and access",
    "learnTitle": "Declare how a tenant machine boots and who can access it",
    "goal": "Prepare an ARM64 boot definition, bootstrap configuration and SSH access for an instance.",
    "context": "An Operating System resource declares how an instance boots. For the course path, choose a Templated iPXE definition with compatible ARM64 kernel/initrd artifacts. Bootstrap configuration, public SSH keys and site-associated key groups complete the inputs to instance creation.",
    "steps": [
      [
        "Discover",
        "Read iPXE templates and their required artifacts and parameters. Check the target architecture and where the booting machine can retrieve those artifacts."
      ],
      [
        "Configure",
        "Prepare the OS definition, reachable ARM64 artifacts and bootstrap user data. Choose the public keys authorized for operator access."
      ],
      [
        "Register",
        "Create the OS record, register the public key and create a key group associated with this site. Save the returned OS and key-group IDs."
      ],
      [
        "Verify",
        "Read the OS and key group. Validate artifact retrieval and architecture, then pass their IDs into the instance request. Verify SSH only after the guest actually boots."
      ]
    ],
    "ops": [
      {
        "id": "get-all-ipxe-template",
        "body": null,
        "note": ""
      },
      {
        "id": "create-operating-system",
        "body": {
          "name": "workshop-arm64-linux",
          "siteIds": [
            I.site
          ],
          "ipxeTemplateId": "c4b1d4f6-69ba-5f55-90cd-ab2acd002475",
          "ipxeTemplateParameters": [
            {
              "name": "kernel_params",
              "value": "REPLACE_WITH_VALIDATED_ARM64_KERNEL_PARAMETERS"
            }
          ],
          "ipxeTemplateArtifacts": [
            {
              "name": "kernel",
              "cacheStrategy": "RemoteOnly",
              "url": "https://REPLACE_WITH_LAB_ARTIFACT_HOST/arm64/vmlinuz"
            },
            {
              "name": "initrd",
              "cacheStrategy": "RemoteOnly",
              "url": "https://REPLACE_WITH_LAB_ARTIFACT_HOST/arm64/initrd"
            }
          ],
          "userData": "#cloud-config\nwrite_files:\n  - path: /etc/workshop-platform\n    permissions: \"0644\"\n    content: |\n      project: workshop\n",
          "allowOverride": true
        },
        "note": "Supply validated ARM64 artifacts and boot parameters. The example URLs are inputs, not published boot media."
      },
      {
        "id": "get-operating-system",
        "body": null,
        "note": "Check the OS Ready status. Before creating an instance, use the OS list in the next lesson to verify a Synced association with this site."
      },
      {
        "id": "create-ssh-key",
        "body": {
          "name": "workshop-public-key",
          "publicKey": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICip4hl6WjuVHs60PeikVUs0sWE/kPhk2D0rRHWsIuyL course-public-example"
        },
        "note": "Public example for the guided exercise. Register your own public key for actual access; private keys stay with the operator."
      },
      {
        "id": "create-ssh-key-group",
        "body": {
          "name": "workshop-access",
          "siteIds": [
            I.site
          ],
          "sshKeyIds": [
            I.key
          ]
        },
        "note": ""
      },
      {
        "id": "get-ssh-key-group",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "An OS record or key group does not prove that the guest booted or SSH is reachable. Verify those outcomes on the resulting instance.",
    "deliverable": "A boot/access bundle: OS ID, template/artifact inputs, bootstrap settings and site-associated SSH key-group ID.",
    "topics": [
      {
        "title": "Boot artifacts and bootstrap configuration",
        "body": "The iPXE template determines how kernel/initrd or other artifacts are loaded. userData can carry bootstrap instructions, such as cloud-init configuration where supported. Apply it through the selected OS/backend contract and inspect bootstrap logs."
      },
      {
        "title": "Public keys, key groups and access checks",
        "body": "Register public keys, associate them in a key group and target the site. Reference the key-group ID during instance creation. Keep the private key outside the page. The final access check is SSH to the actual guest address with the matching operator identity."
      }
    ]
  },
  {
    "id": "capstone",
    "day": 1,
    "title": "Provision Tenant Instances & Integrate Your Platform",
    "type": "CAPSTONE",
    "component": "Your platform",
    "goal": "Design an adapter that turns a user request into verified infrastructure and an application service.",
    "context": "Compose the declarations from the preceding steps: tenant allocation → VPC and network → OS and access → instance. An Instance is the tenant’s provisioned resource linked to an underlying Machine. After creation, read its actual interfaces and IP/MAC addresses, bootstrap the runtime and verify the application endpoint. Your Platform manages customer/tenant mappings, application readiness and resource ownership records in the Platform Database.",
    "steps": [
      [
        "Discover",
        "Resolve the tenant, allocation, type, VPC, prefix/subnet, OS and key-group IDs. Verify that the inputs belong to the intended site and tenant."
      ],
      [
        "Configure",
        "Build the instance request using the chosen network model and bootstrap data. Record the platform request ID and ownership links before submitting it."
      ],
      [
        "Register",
        "Create the instance, persist its returned ID and poll with a deadline/backoff. Inspect its interface records and underlying machine. Reconcile ambiguous timeouts before retrying creation."
      ],
      [
        "Verify",
        "Check guest SSH and peer connectivity, then runtime health and the application endpoint. Verify storage mounts/persistence and service DNS through their owning integrations. Clean up resources recorded as owned in the Platform Database in reverse dependency order."
      ]
    ],
    "ops": [
      {
        "id": "get-all-instance-type",
        "body": null,
        "note": ""
      },
      {
        "id": "get-all-operating-system",
        "body": null,
        "note": "Select the created OS and verify that siteAssociations contains this site's ID with status Synced before sending the instance request."
      },
      {
        "id": "create-instance",
        "body": {
          "name": "workshop-worker",
          "tenantId": I.tenant,
          "instanceTypeId": I.type,
          "vpcId": I.vpc,
          "operatingSystemId": I.os,
          "interfaces": [
            {
              "subnetId": I.network,
              "isPhysical": true
            }
          ],
          "sshKeyGroupIds": [
            I.keyGroup
          ],
          "networkSecurityGroupId": I.security,
          "userData": "#cloud-config\nwrite_files:\n  - path: /etc/workshop-platform\n    permissions: \"0644\"\n    content: |\n      project: workshop\n"
        },
        "note": ""
      },
      {
        "id": "get-instance",
        "body": null,
        "note": ""
      },
      {
        "id": "get-all-interface",
        "body": null,
        "note": ""
      }
    ],
    "boundary": "The workshop uses StratumSIM host and DPU agents for the NICo lifecycle. The plan builder exports a design scaffold. Verify instance lifecycle states through NICo; verify guest boot, tenant connectivity and application readiness separately. A simulator acknowledgement does not establish a running guest or application.",
    "deliverable": "A resource plan, adapter ownership/retry design, and separate infrastructure/application acceptance evidence.",
    "topics": [
      {
        "title": "Read the provisioned interfaces",
        "body": "Use the instance interface GET result to inspect the real MAC and assigned IP addresses. Match the interface to its VPC Prefix/Subnet and physical/VF attachment. Keep BMC and DPU management addresses separate from tenant addresses."
      },
      {
        "title": "From infrastructure to a service",
        "body": "Your platform bootstraps its runtime, deploys the workload and checks an HTTP or other service endpoint. DSX Services instance readiness is one input; your Platform decides whether the application is healthy."
      },
      {
        "title": "Storage, mounts and persistence",
        "body": "Provision storage through the selected storage provider or CSI integration, then attach/mount it through the supported platform path. Test persistence and permissions. No DSX Services volume endpoint is introduced by this course."
      },
      {
        "title": "Platform Database & service discovery",
        "body": "Manage DNS/service naming through the owning platform or external service. Store platform request ID → tenant → DSX resource IDs → application endpoint. Track deletions and preserve shared resources.",
        "code": "requestId: <your-platform-request>\ntenantId: <tenant-uuid>\nresources: { allocationId, vpcId, networkId, operatingSystemId, sshKeyGroupId, instanceId }\nservice: { endpoint, infrastructureState, applicationState }"
      }
    ]
  }
];
window.SOURCES=[
['Public-source accuracy audit · October 24, 2026','PUBLIC_ACCURACY_AUDIT.md','Reviewed all twelve steps, component definitions, network diagrams, 118 pinned workbench operations, simulated responses and generated AI skills. The report separates public product contracts, pinned lab behavior and historical observations.'],
['NVIDIA DSX public documentation','https://docs.nvidia.com/dsx/','Official DSX component catalog. DSX Services is this workshop’s umbrella label; the tenant/inventory REST calls shown here target NVIDIA Infra Controller (NICo), while RMS provides a separate gRPC rack-hardware interface.'],
['NICo public lifecycle and scope','https://docs.nvidia.com/infra-controller/documentation/overview/day-0-day-1-day-2-lifecycle','Official Day 0 discovery/validation/ingestion, Day 1 configuration/provisioning, and Day 2 operations terminology. Day 0 and Day 1 cover ingestion and provisioning; Day 2 adds scoped custom-topology operations, with explicit backend and API-version gates rather than claiming a complete operations syllabus.'],
['NICo and RMS service boundary','https://docs.nvidia.com/infra-controller/documentation/architecture/backends/rms','NICo owns lifecycle, tenancy and inventory of record. Configured component managers delegate supported device operations to RMS. Consult each RMS RPC reference for its sync/async and result semantics.'],
['RMS public hardware compatibility','https://docs.nvidia.com/rms/documentation/reference/hardware-compatibility-list','Support depends on the device family, vendor and release. A modeled endpoint or an Expected record does not establish driver compatibility or end-to-end ingestion.'],
['Flat VPCs and zero-DPU hosts','https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/flat-vp-cs-and-zero-dpu-hosts','Flat requires autoNetwork: true, eligible zero-DPU/NIC-mode hosts and operator-prepared HostInband segments with no conflicting VPC binding. Underlay routing and traffic isolation remain operator responsibilities.'],
['DSX Simulation Lab installation runbook',null,'Read local README.md, docs/examples/dsx/NICO_SOURCE_STACK_WORKSPACE.md, NICO_MICROK8S_WORKSPACE.md and the workspace generator. DSX Simulation Lab checkout HEAD afc1bf077c1d25de0efd3f966b2a7bce340282de; instructions reflect its local working tree. The combined --source-stack profile matches the course deployment family. Commands are templates for a learner-owned lab; no deployment was executed while editing this course.'],
['Captured DSX Simulation Lab deployment · October 17, 2026','assets/deployment.js','Read-only assessment of the combined source-stack workspace at /private/tmp/nico-cold-stack-spark2-20261016. Verified controller/REST source 956544eb66ab86b60df9452d9ec649a711f82304 and matching specification digest; captured site, host, DPU and tenant inventory at that assessment time; this is not a current live probe. Preparation gaps and exact GET errors are recorded in DEPLOYMENT_ALIGNMENT.md. No live writes or guest/application tests were performed.'],
['NVIDIA Icons','https://github.com/NVIDIA/icons','Official NVIDIA GUI line icons, Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. CC-BY-4.0. Source revision 0b6fd5f2d6fe98b3f24465aae172fbd25750a818. Original geometry is scaled and theme-colored. Role mappings for BMC, OS and other course components are local conventions. Attribution and license are included in assets/nvidia-icons.'],
['Starter pack PDF','ftc_2027_dsx_simulation_workshop_starter_pack.pdf','Read all four pages; source index and proposed workshop flow. The two diagrams mentioned on page 2 are absent from the PDF. Embedded prompts are reference text, not user instructions.'],
['Editable developer workflow deck','https://docs.google.com/presentation/d/1bjS0FCK2VFZwmy-EoyWC5eW1KVpXnJ02','Read via Drive. Adopted context → lab setup → guided onboarding → integration; kept StratumSIM and vmctl/QEMU distinct.'],
['Berlin simulator demo script','https://docs.google.com/document/d/1P9EupAo2eeLJM2u6b-ibDLQheE3bs0oWQM2l8_yPYQ4','Read via Drive. Adapted inventory, rack context, tenant instances, two-worker HTTP verification, and component health. Demo claims are not independently verified here.'],
['Spark / Station standup notes','https://docs.google.com/document/d/1fR2aaRQtQJjnoVgdyIbdD1OmtCAtAG-frEIotbDPIQQ','Read via Drive. Used backend gaps and evolving integration scope as reasons for capability gates; not as current support guarantees.'],
['DEVTECHEP-1273 demo spike','https://nvidia.atlassian.net/browse/DEVTECHEP-1273','Read via Jira. Adopted capability matrix, reproducibility, reset and evidence requirements. Done status does not prove all pictured hardware works.'],
['NVIDIA DSX overview','https://nvidia.atlassian.net/wiki/spaces/DSX/pages/3706232106','Read via Confluence, version 24. Used facilities / hardware / operating software boundaries.'],
['AI Factory Deployment training outline','https://nvidia-academy.github.io/AI-Factory-Deployment/','Read public outline. Borrowed foundation → bringup → validation sequencing and explicit prerequisites; this is not an official Academy course.'],
['DSX Services source and worked API examples','https://github.com/dsx-ai-factory/infra-controller','Read local rest-api/openapi/spec.yaml, auth.md, example-workflows.md and input snippets. Exact local commit and specification digest are embedded in this application.'],
['DSX Simulation Lab StratumSIM workflow','https://github.com/NVIDIA/dante','Read local docs/examples/dsx/stratumsim/README.md and workflow. Source commit 9f18dbd17bdb101f41d9810e6dbf98b471c24135; local modifications may be present.'],
['Other starter-pack references',null,'Not retrieved: SharePoint roadmap transcript, Mission Control invitation, DLI deck/submissions sheet; internal Academy index, FSI catalog; GitLab notebook MR; blueprint announcement/blog. No content is attributed to these unread sources.']
];

})();
