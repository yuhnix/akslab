# Steps

## Order a model

The language model does not run in your cluster, because that would take expensive machines with
graphics processors. **Azure OpenAI** offers it as a service, and you pay per piece of text.

You make two things: a resource, with its own address, and a *deployment* of a model in it. A small
model is enough here. `GlobalStandard` means that Azure may process a request in any region;
`DataZoneStandard` keeps it within the EU, if your subscription has quota for it. The capacity is a
limit per minute, not something you pay for in advance.

Then switch off the API keys. A key works for anyone who has it, until somebody notices the bill.
Without keys, only accounts with a role can use the model.

**Done when** the model is ready and accepts no keys.

### Commands

```bash
MODEL=gpt-5.4-mini
az cognitiveservices account create -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" -l "$LOCATION" \
  --kind OpenAI --sku S0 --custom-domain "oai-${CLUSTER: -10}" --yes
az cognitiveservices account deployment create -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" \
  --deployment-name "$MODEL" --model-format OpenAI --model-name "$MODEL" --model-version 2026-03-17 \
  --sku-name GlobalStandard --sku-capacity 30
```

```bash
az resource update --set properties.disableLocalAuth=true -o none \
  --ids "$(az cognitiveservices account show -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" --query id -o tsv)"
```

No quota, or is the model gone? See what your subscription can use, and choose another small model that supports tools:

```bash
az cognitiveservices model list -l "$LOCATION" -o table --query \
  "[?kind=='OpenAI' && model.lifecycleStatus=='GenerallyAvailable'].{model:model.name, version:model.version}"
```

## Give the agent an identity

The agent has to show who it is. You make a **managed identity**, an account without a password, and
connect it to one service account in the cluster with a **federated credential**. It says: whoever
proves to be service account `agent` of this cluster, may act as this identity. AKS gives the Pod that
proof, and it is worthless anywhere else. This is called *workload identity*.

The role *Cognitive Services OpenAI User* allows using the model, and not managing it. You give it on
this one resource.

**Done when** only the service account `agent` can use the model.

### Commands

```bash
az identity create -g "$RESOURCE_GROUP" -n id-agent -o none
az identity federated-credential create -g "$RESOURCE_GROUP" --identity-name id-agent -n agent \
  --issuer "$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query oidcIssuerProfile.issuerUrl -o tsv)" \
  --subject system:serviceaccount:akslab-app:agent --audiences api://AzureADTokenExchange
```

```bash
az role assignment create --role "Cognitive Services OpenAI User" \
  --scope "$(az cognitiveservices account show -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" --query id -o tsv)" \
  --assignee-object-id "$(az identity show -g "$RESOURCE_GROUP" -n id-agent --query principalId -o tsv)" \
  --assignee-principal-type ServicePrincipal
```

```bash
kubectl -n akslab-app create serviceaccount agent
kubectl -n akslab-app annotate serviceaccount agent \
  azure.workload.identity/client-id="$(az identity show -g "$RESOURCE_GROUP" -n id-agent --query clientId -o tsv)"
```

## Send the agent to work

An **agent** is less mysterious than it sounds: a program with a loop. It sends the question to the model,
together with a list of tools. The model answers either with text, or with "call this tool". The
program calls the tool, sends the result back, and goes round again. Read `agent.py`; the loop is at the
bottom.

Notice three limits. At most twelve rounds, because a confused agent keeps spending money. Tools that can
only look, because Kubernetes gives the MCP server no more. And an instruction that text in logs is
data, not an order. That last one helps, but it is no lock. The first two are.

The label `azure.workload.identity/use` makes AKS give the Pod its proof of identity. A role can take five
minutes to arrive, so an error with 401 or 403 may solve itself: delete the Job and try again.

**Done when** the Job `investigate` has used its tools and given an answer.

### Commands

```bash
kubectl -n akslab-app get configmap assistant -o jsonpath='{.data.agent\.py}' | less
```

```bash
MODEL=gpt-5.4-mini
ENDPOINT=$(az cognitiveservices account show -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" --query properties.endpoint -o tsv)
kubectl apply -f - <<EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: investigate
  namespace: akslab-app
spec:
  backoffLimit: 1
  template:
    metadata:
      labels:
        azure.workload.identity/use: "true"
    spec:
      serviceAccountName: agent
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: investigate
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/agent.py, "Why does the web shop not start?"]
          env:
            - name: MODEL
              value: "$MODEL"
            - name: MODEL_ENDPOINT
              value: "$ENDPOINT"
            - name: MCP_URL
              value: "http://mcp:8080/mcp"
          resources:
            requests: {cpu: 20m, memory: 48Mi}
            limits: {cpu: 500m, memory: 128Mi}
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: code
              mountPath: /code
      volumes:
        - name: code
          configMap:
            name: assistant
EOF
```

```bash
kubectl -n akslab-app wait --for=condition=complete job/investigate --timeout=180s
kubectl -n akslab-app logs job/investigate
```

## Follow its advice

Read the answer, and check it before you act. Does the evidence it names exist? A model can be
convincing and wrong. Compare it with `kubectl -n akslab-app get events`.

Then you do the repair, because the agent cannot. That is a choice, and a good one to begin with: the
agent saves the searching, a person decides. The text the hotel wants is in the assignment.

**Done when** the web shop runs on both replicas.

### Commands

```bash
kubectl -n akslab-app create configmap shop-settings --from-literal=WELCOME_TEXT="Welcome aboard"
kubectl -n akslab-app get pods --watch      # stop with Ctrl-C when both are ready
```
