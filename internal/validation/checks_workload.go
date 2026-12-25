package validation

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/manifest"
)

const diskDriver = "disk.csi.azure.com"

// workloadReady passes when the application runs as shipped on every replica. The
// application reports its own health, so what it runs may not have been changed.
func workloadReady(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	raw, err := manifest.Render(t.Scenario, t.Outputs, t.Location, t.Scenario.ManifestFile(), "")
	if err != nil {
		return verdict{}, err
	}
	original, err := kubernetes.Original(raw, w.Namespace, w.Deployment)
	if err != nil {
		return verdict{}, err
	}
	deadline := time.Now().Add(p.Timeout())
	for {
		current, err := t.Kube.AppsV1().Deployments(w.Namespace).Get(ctx, w.Deployment, metav1.GetOptions{})
		if err != nil {
			return verdict{}, err
		}
		if changes := kubernetes.WorkloadChanges(original, current, p.Volume); len(changes) > 0 {
			return fail("The application itself was changed. Restore its original definition and repair the platform around it.", changes...)
		}
		want := int32(1)
		if current.Spec.Replicas != nil {
			want = *current.Spec.Replicas
		}
		if want < w.Replicas || want > w.Replicas && !p.AllowMoreReplicas {
			return fail("The Deployment does not have its original replica count.", fmt.Sprintf("%d replicas configured, %d expected", want, w.Replicas))
		}
		st := current.Status
		evidence := []string{fmt.Sprintf("%d of %d replicas ready", st.ReadyReplicas, want)}
		if st.ObservedGeneration >= current.Generation && st.ReadyReplicas >= want && st.UpdatedReplicas == want && st.Replicas == want {
			return pass("The original application is ready on every replica.", evidence...)
		}
		if !time.Now().Before(deadline) {
			_, last, err := kubernetes.PodEvent(ctx, t.Kube, w.Namespace, w.Deployment, "Unhealthy", regexp.MustCompile("."))
			if err != nil {
				return verdict{}, err
			}
			if last != "" {
				evidence = append(evidence, last)
			}
			return fail("The application is not ready. If you just changed something, wait a moment and check again.", evidence...)
		}
		select {
		case <-ctx.Done():
			return verdict{}, ctx.Err()
		case <-time.After(kubernetes.PollInterval):
		}
	}
}

// workloadNodes returns the nodes on which Ready Pods of the application run.
func workloadNodes(ctx context.Context, t Target) ([]string, error) {
	w := t.Scenario.Spec.Workload
	pods, err := kubernetes.DeploymentPods(ctx, t.Kube, w.Namespace, w.Deployment)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range pods {
		if kubernetes.PodReady(p) && p.Spec.NodeName != "" {
			out = append(out, p.Spec.NodeName)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// placement passes when the application runs only on labelled nodes, and on enough
// of them.
func placement(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	nodes, err := workloadNodes(ctx, t)
	if err != nil {
		return verdict{}, err
	}
	labels, err := kubernetes.NodesByName(ctx, t.Kube)
	if err != nil {
		return verdict{}, err
	}
	key, value, _ := strings.Cut(p.Label, "=")
	for _, n := range nodes {
		if labels[n][key] != value {
			return fail("The application also runs on nodes that are not meant for it.", "node "+n)
		}
	}
	if len(nodes) < p.MinNodes {
		return fail("The application does not run on enough different nodes.", fmt.Sprintf("%d of %d nodes in use", len(nodes), p.MinNodes))
	}
	return pass("The application runs on separate nodes that are meant for it.", nodes...)
}

// volumes returns the application's claims, or a failure when there is none.
func (t Target) volumes(ctx context.Context) ([]kubernetes.Volume, *verdict, error) {
	w := t.Scenario.Spec.Workload
	all, err := kubernetes.WorkloadVolumes(ctx, t.Kube, w.Namespace, w.Deployment)
	if err == nil && len(all) == 0 {
		return nil, &verdict{Fail, "The application no longer uses a persistent volume claim.", nil}, nil
	}
	return all, nil, err
}

// volumeBound passes when the application's claim has an Azure managed disk.
func volumeBound(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	all, bad, err := t.volumes(ctx)
	if err != nil || bad != nil {
		return orZero(bad), err
	}
	var evidence []string
	for _, v := range all {
		name := "claim " + v.Claim.Name
		switch pv := v.Volume; {
		case v.Claim.Status.Phase != corev1.ClaimBound || pv == nil:
			return fail("The storage claim is not bound to a volume.", name)
		case pv.Spec.CSI == nil || pv.Spec.CSI.Driver != diskDriver:
			return fail("The volume is not an Azure managed disk.", name)
		case !slices.Equal(v.Claim.Spec.AccessModes, []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}):
			return fail("The claim no longer asks for its original access mode.", name)
		default:
			size := v.Claim.Status.Capacity[corev1.ResourceStorage]
			if size.Value() < 4<<30 {
				return fail("The volume is smaller than the application needs.", name+" has "+size.String())
			}
			evidence = append(evidence, name+", "+size.String())
		}
	}
	return pass("The storage claim is bound to an Azure managed disk.", evidence...)
}

// volumeTopology passes when the storage class lets the scheduler decide first.
func volumeTopology(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	all, bad, err := t.volumes(ctx)
	if err != nil || bad != nil {
		return orZero(bad), err
	}
	var names []string
	for _, v := range all {
		c := v.Class
		if c == nil {
			return fail("The claim does not use an existing storage class.", "claim "+v.Claim.Name)
		}
		if c.VolumeBindingMode == nil || *c.VolumeBindingMode != storagev1.VolumeBindingWaitForFirstConsumer || len(c.AllowedTopologies) > 0 {
			return fail("The storage class still decides where a disk is created without regard to the Pod that needs it.", "storage class "+c.Name)
		}
		names = append(names, "storage class "+c.Name)
	}
	return pass("Disks are created where the Pod can use them.", names...)
}

func orZero(v *verdict) verdict {
	if v == nil {
		return verdict{}
	}
	return *v
}

// noStoredSecrets passes while the namespace holds no copy of a secret.
func noStoredSecrets(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	names, err := kubernetes.OpaqueSecrets(ctx, t.Kube, t.Scenario.Spec.Workload.Namespace)
	if err != nil {
		return verdict{}, err
	}
	if len(names) > 0 {
		return fail("The namespace holds Kubernetes Secrets; the application must not depend on a stored copy.", names...)
	}
	return pass("No secret is stored in the cluster.")
}

// disruptionBudget passes when the application is protected but can be moved.
func disruptionBudget(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	budgets, err := kubernetes.Budgets(ctx, t.Kube, w.Namespace, w.Deployment)
	if err != nil {
		return verdict{}, err
	}
	if len(budgets) == 0 {
		return fail("No disruption budget protects the application.")
	}
	var evidence []string
	for _, b := range budgets {
		evidence = append(evidence, fmt.Sprintf("%s: %d must stay healthy, %d may be disrupted", b.Name, b.Status.DesiredHealthy, b.Status.DisruptionsAllowed))
		if b.Status.DesiredHealthy < 1 {
			return fail("The disruption budget allows every replica to be removed at once.", evidence...)
		}
		if b.Status.DisruptionsAllowed < 1 {
			return fail("The disruption budget still allows no replica to move.", evidence...)
		}
	}
	return pass("The application is protected and can still be moved.", evidence...)
}
