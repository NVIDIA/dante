# Course alignment with the deployed DSX lab

The host/DPU foundation fits this deployment. Full rack bringup and the tenant Platform capstone are not ready to demonstrate from the current inventory. The course now distinguishes the deployed baseline, the missing tenant prerequisites and rack extensions, and supplies the actual version's CRUD contract.

Assessment: October 17, 2026. Latest retained REST snapshot: **19:02:21 UTC / 12:02:21 PDT**. The published snapshot uses neutral aliases for the site and its DNS suffix. This is a read-only assessment, not an instance boot or application lifecycle test.

## Target and provenance

| Item | Verified value |
|---|---|
| DSX Simulation Lab UI | http://127.0.0.1:8891/nico-ui/#sites |
| REST base through DSX Simulation Lab | `http://127.0.0.1:8891/proxy/nico-rest` |
| Execution host | ARM64 Linux host |
| Provider / tenant organization | `test-org` / `test-org` |
| Site ID | `45ebe51b-d474-4b75-a162-d4e083797cf9` |
| Tenant ID | `46d06f24-4818-4f56-98c4-ceb62d99152e` |
| Provider ID | `58f725da-6569-4ef4-b182-7f03ff8eb2f1` |
| Ready Tenant Account | `69276122-79dd-445b-8e8c-0ee0ed023e18` |
| Deployed controller / REST source | `956544eb66ab86b60df9452d9ec649a711f82304` |
| OpenAPI version | `2.0.0` |
| Exact specification SHA-256 | `2096eb1db2c1767f6b6c9b7e463b7fea04dbcc6b36293527365694b27a8e74d0` |

Read-only SSH inspection verified both remote source checkouts at this revision and the specification digest against the same local Git blob. The UI's site controller version and running image tags agree. The local checkout's newer HEAD was not used as the deployed contract. No source checkout or deployment configuration was changed.

The local OpenAPI proxy returned HTTP 502. The reference therefore comes from the exact verified source file, rather than a successful Swagger download.

## What fits and what needs preparation

| Course area | Actual observation | Course treatment |
|---|---|---|
| Prepared environment | Combined DSX Services, RMS, StratumSIM, vmctl and modeled DPF profile | Start with inventory; installation is instructor preparation |
| Site | One Registered, online site | Real site and organization values populated |
| Three hosts | Three Ready ARM64 hosts; one Cortex-X925 CPU and 8192 MB RAM each; one DPU each | Host OS label and three-host simulated structure fit |
| GPU step | No GPU capability reported by any host | Explain GPU inventory as optional; no GPU execution demonstration claimed |
| BMCs / DPUs | Six explored BMC endpoints; three Ready DPUs; three Expected Machines with DPF enabled | Host-to-DPU and Expected Machine mappings joined by actual machine identity |
| Rack 1 | Zero Rack and Expected Rack records; host declarations have `rackId: null` | Diagram is a simulated layout, not a discovered rack object |
| Rack validation | Site validation returns three `Missing` diffs and zero matches | Rack readiness is unestablished; do not infer a repair from the diff IDs alone |
| NVLink / switches | Zero Expected Switches; `nvLinkPartition: false` | Rack extension requiring a supported profile and registered inventory |
| Shelves / power | Zero Expected Power Shelves and zero racks | Extension; no live power operation executed |
| Compute allocation | Zero instance types, machine/type associations and allocations | Type, association and allocation preparation calls added |
| IP space | One Ready **provider-owned** `10.123.0.0/24`; `tenantId: null` | Allocate a tenant prefix, then use its returned block ID |
| Networking | `nativeNetworking: true`; no VPCs | Use FNN → VPC Prefix → `vpcPrefixId` as the baseline |
| OS | Zero OS records; image-based OS capability disabled; ten iPXE templates | ARM64 Templated iPXE example with explicit artifact/parameter inputs |
| Instances / Platform | Zero instances; no guest/application probe performed | Provisioning and application readiness remain demonstration prerequisites |

The workspace README explicitly says StratumSIM runs alongside the modeled VM site and does **not** automatically register a second simulator site or import its equipment inventory. A running StratumSIM deployment alone does not make its racks, switches or shelves visible in this site's DSX Services inventory.

The service inspection found the core API, REST API, workflow workers, site manager, DHCP, PXE, hardware health, RMS, StratumSIM and DPF control/provisioning services at their desired Ready replica counts. RMS image revision was `ec04289a8d92`; StratumSIM was `ad4203328b94`. This establishes service observations, not successful tenant provisioning. The earlier workspace verification reported 13 running modeled VMs and three operational DPUs; that report is historical evidence rather than a new guest probe.

## Corrected contract mismatches

- **Expected Rack:** deployed creation requires `siteId`, operator-supplied string `rackId`, and `rackProfileId`. The earlier course used a different revision's Expected Rack Group derivation. That endpoint is absent here and returned 404. The step, diagram, definitions and capability matrix now match this version.
- **Rack power:** the request enum uses lowercase `on`, `off`, `cycle`, `forceoff`, `forcecycle`. The previous `On` example was invalid for this endpoint. Machine power has a different enum, including `On`; the extractor preserves these as YAML 1.2 strings.
- **DPF:** existing Expected Machines use `isDpfEnabled: true`; the previous false sample was inappropriate deployment guidance.
- **Expected Machine fields:** this version supports DPU serial references and lifecycle settings, but no create-request `interfaces` field. NIC interfaces are read from discovered inventory.
- **Required query parameters:** DPU listing, Rack listing and rack detail/validation/task reads require `siteId`. The workbench now fills required parameters from the pinned contract.
- **Authorization:** the host's separate health-report GET returns **403** with the current proxy identity. Machine inventory includes inline aggregate health; the course no longer implies that the separate read passed.
- **Tenant collection filters:** instance, subnet and VPC Prefix listing returned 200 with empty arrays without a site filter. Supplying this site's filter returned 403 before tenant allocation. Both the contract's parameter descriptions and this observed distinction are retained.

## What the workbench now contains

The **API workbench → Deployment CRUD reference** is the default API view in every step. It contains **118 supported operations across 24 course resources**, including detail reads, collection reads, create/update/delete calls, bulk Expected Rack replacement, discovery actions, machine and rack power, health overrides, machine/type associations, allocation constraints, status history, IP space, networks, OS templates, instances, instance interfaces, network security groups and SSH access.

Each operation has:

- Its exact HTTP method and deployed API path.
- Editable path/query fields, with required parameters and complete parameter descriptions.
- An editable request example, required/optional body fields, formats/enums and nested request schemas.
- Documented response codes, descriptions and expanded nested schemas.
- Source-derived caller role and behavior notes.
- A copyable curl request through the local DSX Simulation Lab proxy.
- A matching captured GET response where one was collected, including the health-report 403.
- Preparation, polling, ownership and reverse-order cleanup guidance.

Unsupported resource operations are disabled rather than invented. DPUs expose read-only inventory; discovered hosts and racks have no generic create operation. Identity-provider administration is outside this course resource catalog.

Real site/tenant/provider/read identities are populated. Missing or newly created resource IDs use visible `REPLACE_WITH_...` inputs. Mutation detail paths default to course-created IDs rather than the existing paired site, hosts or Expected Machines managed by DSX Simulation Lab. The provider IP Block is used as an allocation source, not falsely passed as an existing tenant block.

The separate **Guided sequence** retains browser exercises and progress. Its missing-resource UUIDs remain simulated fixtures and are not deployment inventory. The CRUD reference is the place to prepare deployment-specific calls. Neither view sends API requests from the browser.

## Before the live Platform demonstration

1. Provider: create an ARM64 instance type, associate eligible unallocated machines, and create a Reserved tenant allocation for compute and an available prefix from the provider IP Block. The `/26` allocation in the example is a planning choice, not verified free space.
2. Tenant: read the derived tenant IP Block. Create an FNN VPC, wait for Ready, and create its VPC Prefix with that returned block ID.
3. Prepare a tested ARM64 Templated iPXE OS. The `kernel-initrd` template exists, but its required reachable kernel/initrd artifacts and boot parameters still need validation. Template presence is not OS boot evidence.
4. Register public SSH keys and a site-associated key group. Use the returned OS, type, network and key-group IDs in instance creation.
5. Poll the actual instance with deadlines/backoff. Verify guest SSH, peer connectivity, runtime bootstrap and the application endpoint separately. Keep request-to-resource ownership records for cleanup.
6. For a rack-scale extension, separately prepare the backend rack profile and register/discover the corresponding hardware. Do not turn the simulated Rack 1 into inventory merely by changing a label.

These steps were documented and populated, **not executed**. No POST, PATCH, PUT or DELETE was sent to the running deployment during this assessment.

## Evidence and maintenance

- `assets/deployment.js`: sanitized GET bodies, exact request paths, status codes and observation timestamps. 34 retained requests: 33 HTTP 200, one HTTP 403.
- `assets/contract.js`: deployed contract metadata, full component schemas, operation parameters, response metadata and source digest.
- `scripts/capture_deployment.py`: repeatable GET-only snapshot capture; removes credential and token fields before saving.
- `scripts/extract_contract.py --spec <verified-spec.yaml> --commit <verified-revision>`: deliberate source pinning; supports all selected detail CRUD and preserves power-state strings.
- `tests/crud-contract.cjs` and `tests/validate-schema.py`: operation/source/binding checks and schema validation of 43 body templates after typed placeholders are bound. This verifies request shape, not backend acceptance, available capacity, authentication or artifact bootability.
- `tests/crud-workbench.cjs`: every operation selectable, correct host mapping, curl copying, invalid JSON handling, observed-response matching, read-only restrictions and mobile/dark layouts. It asserts no API requests are emitted.

Refresh the snapshot and review the course's baseline notes when the deployment changes. A snapshot refresh does not prove lifecycle completion.

The course now includes eleven steps and a shared logical resource explorer. Capacity, VPC networking, boot/access and instance interfaces are connected to the hardware steps; ownership distinguishes DSX Services declarations, your platform and external services. The additional interface GET is derived from the same pinned contract; no new deployment observation is implied.

Validation covers all eleven guided steps, 15 guided request bodies, all 118 reference operations, 43 bound CRUD body examples, step/component diagrams, overview hardware navigation, clipboard generation, observed-response matching, themes and mobile layouts. The browser checks emit no lab API requests. The retained live reads include one authorization denial rather than a substituted successful fixture.
