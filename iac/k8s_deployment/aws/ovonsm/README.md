# NVCF Platform Core - BYOC (Bring Your Own Cluster)

This project provides a modular and extensible infrastructure-as-code foundation for deploying the NVCF platform across different cloud providers.

## Project Structure

```
nvcf-platform-core/
├── byoc/
│   ├── base/                    # Base components and interfaces
│   │   ├── main.tf             # Common infrastructure components
│   │   ├── variables.tf        # Common variables
│   │   ├── outputs.tf          # Common outputs
│   │   └── providers.tf        # Provider configurations
│   │
│   ├── eks/                    # EKS cluster configuration
│   │   ├── main.tf             # EKS cluster and node groups
│   │   ├── variables.tf        # EKS-specific variables
│   │   ├── outputs.tf          # EKS-specific outputs
│   │   ├── security.tf         # Security groups and rules
│   │   ├── terraform.tfvars    # Variable values
│   │   └── storage/            # EKS storage components
│   │       ├── ebs.tf          # EBS storage classes
│   │       └── ebs_csi.tf      # EBS CSI driver configuration
│   │
│   └── examples/               # Example configurations
│       └── aws/                # AWS-specific examples
│
└── modules/                    # Reusable Terraform modules
    ├── kubernetes/             # Kubernetes-related modules
    └── storage/                # Storage-related modules
```

## Design Principles

1. **Modularity**: Components are organized into logical modules that can be reused across different cloud providers.
2. **Extensibility**: The base layer provides interfaces that can be implemented by different cloud providers.
3. **Separation of Concerns**: Clear separation between common, cloud-provider-specific, and service-specific components.
4. **Reusability**: Common patterns and components are extracted into reusable modules.

## Usage

1. Start with the base configuration in the `base` directory
2. Add cloud-provider-specific components from the respective provider directory
3. Customize the configuration using variables and terraform.tfvars
4. Apply the configuration using Terraform

## Cloud Provider Support

Currently supported cloud providers:
- AWS (with EKS)

Planned support:
- Azure (with AKS)
- GCP (with GKE)

## Implementation Notes

### Security Group Rules

For AWS security group rules, you may need to add the following rules manually or through a separate module:

```hcl
# Example security group rules
resource "aws_security_group_rule" "cluster_ingress" {
  type              = "ingress"
  from_port         = 443
  to_port           = 443
  protocol          = "tcp"
  cidr_blocks       = ["0.0.0.0/0"]
  security_group_id = aws_security_group.eks_cluster.id
}

resource "aws_security_group_rule" "nodes_ingress" {
  type              = "ingress"
  from_port         = 0
  to_port           = 65535
  protocol          = "tcp"
  source_security_group_id = aws_security_group.eks_cluster.id
  security_group_id = aws_security_group.eks_nodes.id
}
```

## Contributing

When adding new components:
1. Place common, reusable components in the `modules` directory
2. Place cloud-provider-specific components in the respective provider directory
3. Update documentation and examples accordingly
4. Follow the established directory structure and naming conventions 
