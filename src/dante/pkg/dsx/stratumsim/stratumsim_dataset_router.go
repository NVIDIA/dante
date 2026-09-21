// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

//go:embed stratumsim_dataset_router.py
var stratumSIMDatasetRouter string

type StratumSIMDatasetRouterRequest struct {
	Namespace          string                   `json:"namespace"`
	Service            string                   `json:"service"`
	SHA256             string                   `json:"sha256"`
	Image              string                   `json:"image"`
	Model              *dataset.Model           `json:"model"`
	Preserved          []StratumSIMPreservedBMC `json:"preserved,omitempty"`
	PerformanceProfile string                   `json:"performance_profile,omitempty"`
	Username           string                   `json:"-"`
	Password           string                   `json:"-"`
}

type StratumSIMPreservedBMC struct {
	Address string `json:"address"`
	MAC     string `json:"mac"`
	Serial  string `json:"serial"`
}

// PrepareStratumSIMDatasetRouter adds a separate, unprivileged routing pod to
// the owned dataset namespace. It neither restarts StratumSIM nor changes
// NICo's site-wide BMC proxy. That switch requires a separately verified route
// inventory and must not intercept unrelated physical or vmctl BMCs.
func (c Client) PrepareStratumSIMDatasetRouter(req StratumSIMDatasetRouterRequest) (string, error) {
	if _, err := WithDatasetPerformance(context.Background(), req.PerformanceProfile); err != nil {
		return "", err
	}
	if !validKubernetesName(req.Namespace) || !validKubernetesName(req.Service) || len(req.SHA256) != 64 || req.Model == nil || len(req.Model.Devices) == 0 {
		return "", fmt.Errorf("dataset router requires the exact deployment and nonempty identity model")
	}
	if _, err := ResolveStratumSIMRedfishProxyImage(req.Image, "", "", ""); err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("stratumsim-dataset-router.%s.svc.cluster.local:443", req.Namespace)
	if dante_exec.DefaultExecMode == "dry-run" {
		return endpoint, dante_exec.RecordActionEvent("stratumsim prepare isolated dataset Redfish router", map[string]any{"namespace": req.Namespace, "devices": len(req.Model.Devices)})
	}
	if !c.remote {
		return "", fmt.Errorf("dataset router requires the remote Kubernetes client")
	}
	configuration, err := json.Marshal(map[string]any{"configuration": req, "router": stratumSIMDatasetRouter})
	if err != nil {
		return "", err
	}
	// The inspected pod UID is part of the routing configuration. Reconciliation
	// refreshes it after simulator replacement instead of routing to a stale IP.
	const script = `import base64,gzip,hashlib,http.client,json,os,ssl,subprocess,sys
request=json.load(sys.stdin); config=request['configuration']; source=request['router']
replicas=4 if config.get('performance_profile')=='stress' else 1
ns=config['namespace']; name='stratumsim-dataset-router'
def kube(*args, data=None):
 p=subprocess.run(['sudo','-n','microk8s','kubectl',*args],input=data,text=True,check=True,stdout=subprocess.PIPE)
 return p.stdout
def get(kind,name):
 value=kube('get',kind,name,'-n',ns,'--ignore-not-found','-o','json')
 return json.loads(value) if value.strip() else None
owner={'app.kubernetes.io/managed-by':'DANTE','app.kubernetes.io/name':name}
def owned(obj):
 return obj and obj['metadata'].get('labels',{}).get('app.kubernetes.io/managed-by')=='DANTE'
namespace=get('namespace',ns); deployment=get('deployment',config['service'])
if not owned(namespace) or not owned(deployment) or deployment['metadata'].get('annotations',{}).get('dante.nvidia.com/dataset-sha256')!=config['sha256']:
 raise RuntimeError('dataset router ownership or source fingerprint mismatch')
pods=json.loads(kube('get','pods','-n',ns,'-l','app='+config['service'],'-o','json'))['items']
pods=[p for p in pods if not p['metadata'].get('deletionTimestamp') and p['status'].get('phase')=='Running'
      and any(c.get('type')=='Ready' and c.get('status')=='True' for c in p['status'].get('conditions',[]))]
if len(pods)!=1 or not owned(pods[0]) or not pods[0]['status'].get('podIP'):
 raise RuntimeError('dataset router requires exactly one ready owned simulator pod')
for kind in ('configmap','deployment','service'):
 existing=get(kind,name)
 if existing and (not owned(existing) or existing['metadata'].get('annotations',{}).get('dante.nvidia.com/dataset-sha256')!=config['sha256']):
  raise RuntimeError('refusing to replace foreign dataset router '+kind)
preserved=[]
if config.get('preserved'):
 services=json.loads(kube('get','services','--all-namespaces','-l','app.kubernetes.io/managed-by=DANTE','-o','json'))['items']
 candidates=[]
 for svc in services:
  meta=svc['metadata']; other=meta['namespace']
  if other==ns: continue
  deploy_text=kube('get','deployment',meta['name'],'-n',other,'--ignore-not-found','-o','json')
  if not deploy_text.strip(): continue
  deploy=json.loads(deploy_text)
  if not owned(deploy) or deploy['metadata'].get('annotations',{}).get('dante.nvidia.com/dataset-sha256'): continue
  if not any(c['name']=='bmc-identity-proxy' for c in deploy['spec']['template']['spec']['containers']): continue
  ports=[p['port'] for p in svc['spec']['ports'] if p.get('name')=='redfish']
  if len(ports)!=1: continue
  endpoint=meta['name']+'.'+other+'.svc.cluster.local'
  connection=http.client.HTTPSConnection(svc['spec']['clusterIP'],ports[0],timeout=10,context=ssl._create_unverified_context())
  auth=base64.b64encode((os.environ['DANTE_DATASET_BMC_USER']+':'+os.environ['DANTE_DATASET_BMC_PASSWORD']).encode()).decode()
  def read(path):
   connection.request('GET',path,headers={'Authorization':'Basic '+auth})
   response=connection.getresponse(); body=response.read(4<<20)
   if response.status!=200: raise RuntimeError('cannot verify existing StratumSIM route')
   return json.loads(body)
  try:
   bmc=read('/redfish/v1/Managers/bmc/EthernetInterfaces/eth0')
   systems=read('/redfish/v1/Systems')['Members']
   if len(systems)!=1: raise RuntimeError('ambiguous existing simulator systems')
   system=read(systems[0]['@odata.id'])
   candidates.append({'upstream':endpoint,'redfish_port':ports[0],'mac':bmc['MACAddress'],'serial':system['SerialNumber']})
  finally: connection.close()
 for expected in config['preserved']:
  matches=[c for c in candidates if c['mac'].lower()==expected['mac'].lower() and c['serial']==expected['serial']]
  if len(matches)!=1: raise RuntimeError('existing NICo BMC has no exact owned simulator route; refusing site-wide routing')
  preserved.append(dict(matches[0],bmc_address=expected['address'],role='passthrough'))
routes=json.dumps({'simulator_pod_ip':pods[0]['status']['podIP'],'simulator_pod_uid':pods[0]['metadata']['uid'],'model':config['model'],'preserved':preserved},sort_keys=True)
compressed=base64.b64encode(gzip.compress(routes.encode(),mtime=0)).decode()
if len(compressed)+len(source)>750000: raise RuntimeError('dataset routing exceeds the bounded ConfigMap budget; shard the selected inventory')
metadata={'name':name,'namespace':ns,'labels':owner,'annotations':{'dante.nvidia.com/dataset-sha256':config['sha256']}}
command='openssl req -x509 -newkey rsa:2048 -nodes -days 7 -subj /CN=stratumsim-dataset-router -keyout /tmp/key.pem -out /tmp/cert.pem >/dev/null 2>&1 && exec python3 /etc/dataset/router.py --routes /etc/dataset/routes.json.gz --certificate /tmp/cert.pem --key /tmp/key.pem'
container={'name':name,'image':config['image'],'imagePullPolicy':'IfNotPresent','command':['/bin/sh','-ec',command],
 'ports':[{'name':'redfish','containerPort':10443}],
 'securityContext':{'runAsUser':10001,'runAsNonRoot':True,'allowPrivilegeEscalation':False,'capabilities':{'drop':['ALL']}},
 'readinessProbe':{'tcpSocket':{'port':'redfish'}},
 'volumeMounts':[{'name':'config','mountPath':'/etc/dataset','readOnly':True}]}
objects=[{'apiVersion':'v1','kind':'ConfigMap','metadata':metadata,'data':{'router.py':source},'binaryData':{'routes.json.gz':compressed}},
 {'apiVersion':'apps/v1','kind':'Deployment','metadata':metadata,'spec':{'replicas':replicas,'selector':{'matchLabels':{'app':name}},
 'template':{'metadata':{'labels':dict(owner,app=name),'annotations':{'dante.nvidia.com/router-sha256':hashlib.sha256((routes+source).encode()).hexdigest()}},
 'spec':{'automountServiceAccountToken':False,'containers':[container],'volumes':[{'name':'config','configMap':{'name':name}}]}}}},
 {'apiVersion':'v1','kind':'Service','metadata':metadata,'spec':{'selector':{'app':name},'ports':[{'name':'redfish','port':443,'targetPort':'redfish'}]}}]
# Avoid kubectl's last-applied annotation duplicating a large route catalog.
# Ownership was checked above; resourceVersion makes replacement compare-and-swap.
old_config=get('configmap',name)
if old_config:
 objects[0]['metadata']=dict(objects[0]['metadata'],resourceVersion=old_config['metadata']['resourceVersion'])
 kube('replace','-f','-',data=json.dumps(objects[0]))
else:
 kube('create','-f','-',data=json.dumps(objects[0]))
kube('apply','-f','-',data=json.dumps({'apiVersion':'v1','kind':'List','items':objects[1:]}))
kube('rollout','status','deployment/'+name,'-n',ns,'--timeout=120s')
print('DANTE_DATASET_ROUTER_READY')
`
	// Pass large inventories through stdin, not a Linux ARG_MAX-limited argument.
	command := "python3 -c " + nico.ShellQuote(script) + " <<'DANTE_DATASET_ROUTER_INPUT'\n" + string(configuration) + "\nDANTE_DATASET_ROUTER_INPUT\n"
	output, err := c.RemoteScriptCapture(c.WithRemoteKubeconfig(command), map[string]string{"DANTE_DATASET_BMC_USER": req.Username, "DANTE_DATASET_BMC_PASSWORD": req.Password})
	if err != nil {
		return "", fmt.Errorf("prepare isolated dataset router: %w", err)
	}
	if !strings.Contains(output, "DANTE_DATASET_ROUTER_READY") {
		return "", fmt.Errorf("dataset router readiness was not confirmed")
	}
	return endpoint, nil
}
