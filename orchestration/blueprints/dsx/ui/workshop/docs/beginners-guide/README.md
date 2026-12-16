# Your first NVL72 workshop

Start in the deployment Visualizer and open **Links → DSX Workshop**. Use the paired site throughout the course. The rack label in the bundled equipment is `nvl72-r01`.

1. Open the live rack and select a compute tray. Inspect its host OS and BMC, then locate both BlueField OS and BMC pairs. The rack contains 18 compute trays and 36 DPUs.
2. Read the Expected Rack and its profile, `DEVLAB_NVL72_NVIDIA`. Match the 18 expected machines to their BMC MACs and chassis serials. Each host declaration includes both attached DPU serials.
3. In the switch and power lessons, select each of the nine NVLink trays and eight shelves. The six Ethernet switches appear separately in the rack. Read discovery and validation results before allocating hosts.
4. Select an available host, associate its instance type and allocate compute and address space to the tenant. Create the subnet, prepare the OS and access key, then provision the instance.
5. Read the tenant interface and gateway from the instance response. Use the rack terminal to check the guest interface and route. For the east-west exercise, select three allocated machines from the full rack.

[Authored equipment](../../../../devlab/container/rack-configs/nvl72/equipment.yaml) · [Workshop address plan](../../assets/guides/workshop-address-plan.html) · [Deployment and acceptance](../../../../examples/full-deploy-inputs/devlab.md)
