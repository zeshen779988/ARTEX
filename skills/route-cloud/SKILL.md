---
name: route-cloud
description: 【路由】云安全先读这个：Docker逃逸/K8s攻击链/AWS IAM提权/阿里云/腾讯云/Azure/Serverless/云元数据。内含云专项 skill 索引。
---

# route-cloud · 云环境 / 容器

## 何时用

目标在 AWS/阿里云/腾讯云/Azure/GCP，或涉及 Docker 逃逸、K8s 攻击链、Serverless、云元数据。

## 用法（索引，不是方法论本身）

1. 从下表按目标特征挑 **1–2 个**最匹配的 `skill 名`；
2. 调 `Skill("<skill 名>")` 读完整方法论；
3. 按方法论执行；出现新方向再回到对应 `route-*` 转向。

## 索引

| skill 名 | 何时用 |
|---|---|
| `aliyun-pentesting` | 阿里云渗透测试方法论。当目标使用阿里云服务、发现 oss-*.aliyuncs.com 资产、获取阿里云 AccessKey（LTAI 开头… |
| `aws-iam-policy-analysis` | AWS IAM / Resource Policy 分析方法论。当目标涉及 AWS 云服务且提供了 IAM Policy、Resource … |
| `aws-iam-privesc` | AWS IAM 权限提升专项方法论。当已获取 AWS 凭据并需要提升权限、发现当前 IAM 用户/角色权限有限需要横向或纵向提权、或需要分析… |
| `aws-pentesting` | AWS 云环境渗透测试总体方法论。当目标使用 AWS 云服务、发现 AWS 相关资产（S3 Bucket/EC2 实例/Lambda 函数/… |
| `aws-post-exploit` | AWS 后渗透与持久化专项。当已获取 AWS 高权限（Admin/PowerUser）或特定服务权限后，需要进行数据窃取、横向移动到其他账户… |
| `azure-ad-attack` | Azure AD / Entra ID 攻击方法论。当目标使用 Microsoft 365/Azure 云环境、发现 Azure AD 认证… |
| `azure-hybrid-lateral` | Azure Cloud 到本地 AD 的横向移动方法论。当已获取 Azure/Entra ID 权限并需要穿越到本地 Active Dire… |
| `azure-pentesting` | Azure 云环境渗透测试总体方法论。当目标使用 Azure/Microsoft 365/Entra ID、发现 Azure 相关资产（Bl… |
| `cicd-pipeline-attack` | CI/CD 流水线与供应链攻击方法论。当发现目标使用 GitHub Actions/Jenkins/GitLab CI/CircleCI/T… |
| `cloud-aksk-exploit` | 云凭据(AK/SK)泄露后的完整利用链。当通过信息泄露/.env文件/git泄露/SSRF元数据获取到云平台 Access Key 和 Se… |
| `cloud-iam-audit` | 云 IAM 权限审计与提权。当获取了云平台凭据（AWS AK/SK、Azure SPN、GCP SA、腾讯云 SecretId/Secret… |
| `cloud-metadata` | 云元数据利用。当通过 SSRF 或已获取的 shell 可以访问云实例元数据服务时使用。覆盖 AWS/Azure/GCP/阿里云/腾讯云的元… |
| `docker-pentesting` | Docker 安全测试与容器渗透方法论。当需要评估 Docker 容器、Docker Daemon、Docker Registry、镜像层、… |
| `gcp-exploit` | GCP 云环境攻击方法论。当目标使用 Google Cloud Platform、发现 GCP Service Account/Metada… |
| `gcp-pentesting` | GCP 云环境渗透测试总体方法论。当目标使用 Google Cloud Platform、发现 GCP 相关资产（GCS Bucket/Co… |
| `gcp-workspace-pivot` | GCP 到 Google Workspace 的穿越攻击方法论。当已获取 GCP Service Account 或 Project 权限并… |
| `huawei-pentesting` | 华为云渗透测试方法论。当目标使用华为云服务、发现 obs.*.myhuaweicloud.com 资产、获取华为云 AK/SK、在 ECS … |
| `k8s-container-escape` | Kubernetes 容器逃逸与集群攻击。当目标运行在 K8s 环境中、发现 6443/10250/2379 端口、获取到 ServiceA… |
| `k8s-ingress-nightmare` | IngressNightmare (CVE-2025-1974) — Kubernetes Ingress-NGINX Admission … |
| `k8s-istio-bypass` | Istio Service Mesh 安全策略绕过。当目标 K8s 集群使用 Istio、请求被 AuthorizationPolicy 拒… |
| `k8s-network-recon` | Kubernetes 集群内网络侦察与服务发现。当已获得 Pod Shell、需要发现集群内其他服务、执行 K8s 内网扫描时使用。覆盖 D… |
| `k8s-sidecar-attack` | Kubernetes Sidecar 容器流量劫持与敏感信息窃取。当目标 Pod 存在 Istio/Envoy/Linkerd sideca… |
| `k8s-storage-exploit` | Kubernetes 存储与文件共享利用。当 Pod 挂载了 NFS/EFS/PV/ConfigMap/Secret、发现 /efs 或 /… |
| `k8s-webhook-abuse` | Kubernetes Admission Webhook 滥用与策略引擎利用。当集群存在 Kyverno/OPA Gatekeeper/自定… |
| `oss-bucket-exploit` | 对象存储（S3/OSS/COS/OBS）Bucket 误配利用。当发现 AWS S3、阿里云 OSS、腾讯云 COS、华为云 OBS 等对象… |
| `serverless-attack` | Serverless/云函数安全测试与攻击。当目标涉及 AWS Lambda、腾讯云 SCF、阿里云 FC、Azure Functions … |
| `tencent-pentesting` | 腾讯云渗透测试方法论。当目标使用腾讯云服务、发现 cos.*.myqcloud.com 资产、获取腾讯云 SecretId/SecretKe… |

## 转向

- 拿到云凭据后 → route-postexploit；横向 → route-lateral
