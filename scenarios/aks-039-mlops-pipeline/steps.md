# Steps

## Train the first model

A **model** is a small file with numbers that a program calculated from examples. Here the
examples are days: how warm it was, whether it was weekend, and how much was sold. Making
that file is called *training*.

Training is work that ends, so it is a **Job**. The result has to outlive the Job, so it
goes to a disk of its own. That disk is your **model registry**: every version gets a folder
with the numbers and a *card*. The card says from which file the model was made, with a
fingerprint of that file, and how good it is.

How good is it? The Job gives every model an **exam**: days that it never saw while
training. An error of 13 means that its predictions are 13 percent off. The first model is
approved, because nothing better exists.

**Done when** the Job `train-v1` has put an approved model on the disk.

### Commands

```bash
kubectl -n akslab-app get configmap pipeline -o jsonpath='{.data.train\.py}' | less
```

```bash
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: models
  namespace: akslab-app
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: managed-csi
  resources:
    requests:
      storage: 1Gi
---
apiVersion: batch/v1
kind: Job
metadata:
  name: train-v1
  namespace: akslab-app
spec:
  backoffLimit: 1
  template:
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: train-v1
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/train.py, v1, /code/spring.csv]
          resources:
            requests:
              cpu: 20m
              memory: 48Mi
            limits:
              cpu: 500m
              memory: 192Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: pipeline
              mountPath: /code
            - name: models
              mountPath: /models
      volumes:
        - name: pipeline
          configMap:
            name: pipeline
        - name: models
          persistentVolumeClaim:
            claimName: models
EOF
```

```bash
kubectl -n akslab-app wait --for=condition=complete job/train-v1 --timeout=180s
kubectl -n akslab-app logs job/train-v1
```

## Put it to work

A model on a disk does nothing yet. A second program reads it at the start and then answers
questions over HTTP. This is called *serving*, or *inference*. It has other needs than
training: it runs always, on two replicas, and uses little.

Which version it uses is a setting of the Deployment, `MODEL_VERSION`. Not "the newest",
because then nobody decides about it, and two replicas could answer differently. The program
refuses a model without approval.

Both replicas and the Job share one disk. That works because this cluster has one node; an
Azure disk belongs to one node at a time. With more nodes you would use Azure Files or blob
storage.

**Done when** both replicas serve an approved version.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: predictor
  namespace: akslab-app
  labels:
    app.kubernetes.io/name: predictor
spec:
  replicas: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: predictor
  template:
    metadata:
      labels:
        app.kubernetes.io/name: predictor
    spec:
      automountServiceAccountToken: false
      enableServiceLinks: false
      terminationGracePeriodSeconds: 5
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: app
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/serve.py]
          env:
            - name: MODEL_VERSION
              value: "v1"
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 5
            timeoutSeconds: 4
            failureThreshold: 2
          resources:
            requests:
              cpu: 20m
              memory: 48Mi
            limits:
              cpu: 500m
              memory: 192Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: pipeline
              mountPath: /code
            - name: models
              mountPath: /models
      volumes:
        - name: pipeline
          configMap:
            name: pipeline
        - name: models
          persistentVolumeClaim:
            claimName: models
---
apiVersion: v1
kind: Service
metadata:
  name: predictor
  namespace: akslab-app
spec:
  selector:
    app.kubernetes.io/name: predictor
  ports:
    - name: http
      port: 8080
      targetPort: 8080
EOF
```

```bash
kubectl -n akslab-app rollout status deployment predictor --timeout=120s
```

```bash
kubectl -n akslab-app exec deployment/predictor -- python3 -c \
  "import urllib.request as u; print(u.urlopen('http://predictor:8080/predict?temperature=29&weekend=yes').read().decode())"
```

## Train a better one

The first model only knows February to April. It has never seen a hot day, so it cannot know
that people buy much more above 18 degrees. By now there are figures of a whole year.

You make version two **next to** version one. The predictor does not notice. The new model
takes the same exam, and is approved only when its error is smaller than that of the best
model so far. Such a rule is called a *quality gate*. It compares both on the same days,
because two numbers from different exams say nothing.

**Done when** `v2` is approved.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: batch/v1
kind: Job
metadata:
  name: train-v2
  namespace: akslab-app
spec:
  backoffLimit: 1
  template:
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: train-v2
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/train.py, v2, /code/year.csv]
          resources:
            requests:
              cpu: 20m
              memory: 48Mi
            limits:
              cpu: 500m
              memory: 192Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: pipeline
              mountPath: /code
            - name: models
              mountPath: /models
      volumes:
        - name: pipeline
          configMap:
            name: pipeline
        - name: models
          persistentVolumeClaim:
            claimName: models
EOF
```

```bash
kubectl -n akslab-app wait --for=condition=complete job/train-v2 --timeout=180s
kubectl -n akslab-app logs job/train-v2
```

## Refuse a worse one

More data is not always better. In September the shop got a new weather station, and it
reports degrees **Fahrenheit**. Nobody noticed: the file looks fine, every column is filled,
and training succeeds without an error.

Train on it, and look at the card. The Job itself succeeds, because it did its work, but the
model fails its exam. This is what the gate is for. Software usually breaks with an error
message. A model breaks silently.

Try to serve it as well, if you like: set `MODEL_VERSION` to `v3`. The new Pod refuses to
start, and the old ones keep working, because a Deployment removes them only when the new
ones are ready.

**Done when** `v3` was trained and refused.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: batch/v1
kind: Job
metadata:
  name: train-v3
  namespace: akslab-app
spec:
  backoffLimit: 1
  template:
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: train-v3
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/train.py, v3, /code/new-station.csv]
          resources:
            requests:
              cpu: 20m
              memory: 48Mi
            limits:
              cpu: 500m
              memory: 192Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: pipeline
              mountPath: /code
            - name: models
              mountPath: /models
      volumes:
        - name: pipeline
          configMap:
            name: pipeline
        - name: models
          persistentVolumeClaim:
            claimName: models
EOF
```

```bash
kubectl -n akslab-app wait --for=condition=complete job/train-v3 --timeout=180s
kubectl -n akslab-app logs job/train-v3
```

## Go live, and know the way back

Now you put version two to work. You change one setting, and Kubernetes replaces the
replicas one by one.

Ask for a hot Saturday again. The answer should be much higher than that of version one.

Also try the way back, *before* you need it: `kubectl rollout undo` returns to version one
within seconds, because that version never left the disk. Do it once more to return to
version two.

**Done when** both replicas serve `v2`.

### Commands

```bash
kubectl -n akslab-app set env deployment/predictor MODEL_VERSION=v2
kubectl -n akslab-app rollout status deployment predictor --timeout=120s
```

```bash
kubectl -n akslab-app exec deployment/predictor -- python3 -c \
  "import urllib.request as u; print(u.urlopen('http://predictor:8080/predict?temperature=29&weekend=yes').read().decode())"
```

```bash
# The way back, and forward again
kubectl -n akslab-app rollout undo deployment/predictor
kubectl -n akslab-app rollout status deployment predictor --timeout=120s
kubectl -n akslab-app rollout undo deployment/predictor
kubectl -n akslab-app rollout status deployment predictor --timeout=120s
```
