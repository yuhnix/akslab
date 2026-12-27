package validation

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yuhnix/akslab/internal/catalog"
)

// added returns a Deployment that the learner made, or why it is not ready.
func (t Target) added(ctx context.Context, name string) (*appsv1.Deployment, verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	d, err := t.Kube.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		v, _ := fail("The Deployment does not exist yet.", "expected Deployment "+name+" in namespace "+ns)
		return nil, v, nil
	}
	if err != nil {
		return nil, verdict{}, err
	}
	want := int32(1)
	if d.Spec.Replicas != nil {
		want = *d.Spec.Replicas
	}
	st := d.Status
	if want < 1 || st.ObservedGeneration < d.Generation || st.ReadyReplicas < want || st.UpdatedReplicas < want || st.Replicas != want {
		v, _ := fail("The Deployment exists, but not every replica is ready. If this lasts, `kubectl describe pod` tells why.",
			fmt.Sprintf("%s: %d of %d replicas ready", name, st.ReadyReplicas, want))
		return nil, v, nil
	}
	return d, verdict{}, nil
}

// deploymentSetting passes when a Deployment runs with the right value of one
// environment variable, given directly or through a ConfigMap.
func deploymentSetting(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	d, v, err := t.added(ctx, p.Deployment)
	if err != nil || d == nil {
		return v, err
	}
	value, err := t.setting(ctx, d, p.Name)
	if err != nil {
		return verdict{}, err
	}
	evidence := fmt.Sprintf("%s=%s", p.Name, clip(value))
	if !regexp.MustCompile(p.Pattern).MatchString(value) {
		return fail("The Deployment runs, but with another setting than this step asks for.", evidence)
	}
	return pass("The Deployment runs with the right setting.", evidence)
}

// setting returns an environment variable of the first container that has it.
func (t Target) setting(ctx context.Context, d *appsv1.Deployment, name string) (string, error) {
	from := func(ref, key string) (string, error) {
		m, err := t.Kube.CoreV1().ConfigMaps(d.Namespace).Get(ctx, ref, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return m.Data[key], nil
	}
	for _, c := range d.Spec.Template.Spec.Containers {
		for _, e := range c.Env {
			switch {
			case e.Name != name:
			case e.ValueFrom != nil && e.ValueFrom.ConfigMapKeyRef != nil:
				return from(e.ValueFrom.ConfigMapKeyRef.Name, e.ValueFrom.ConfigMapKeyRef.Key)
			default:
				return e.Value, nil
			}
		}
		for _, e := range slices.Backward(c.EnvFrom) { // the last one wins
			if e.ConfigMapRef == nil {
				continue
			}
			if v, err := from(e.ConfigMapRef.Name, name); err != nil || v != "" {
				return v, err
			}
		}
	}
	return "", nil
}

// readsOnly passes when a Deployment gets its data from the listed ConfigMaps, all
// of them, and from nowhere else.
func readsOnly(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	d, v, err := t.added(ctx, p.Deployment)
	if err != nil || d == nil {
		return v, err
	}
	read := sources(d.Spec.Template.Spec)
	for _, m := range p.ConfigMaps {
		if !read["ConfigMap "+m] {
			return fail("The Deployment misses something that it needs.", "not used: ConfigMap "+m)
		}
		delete(read, "ConfigMap "+m)
	}
	if len(read) > 0 {
		return fail("The Deployment can read more than was agreed.", slices.Sorted(maps.Keys(read))...)
	}
	return pass("The Deployment can read what was agreed, and nothing else.")
}

// sources lists everything that a Pod can read, apart from scratch space and what
// Kubernetes tells it about itself.
func sources(spec corev1.PodSpec) map[string]bool {
	out := map[string]bool{}
	for _, v := range spec.Volumes {
		switch {
		case v.ConfigMap != nil:
			out["ConfigMap "+v.ConfigMap.Name] = true
		case v.Projected != nil:
			for _, s := range v.Projected.Sources {
				switch {
				case s.ConfigMap != nil:
					out["ConfigMap "+s.ConfigMap.Name] = true
				case s.DownwardAPI != nil, s.ServiceAccountToken != nil:
				default:
					out["volume "+v.Name] = true
				}
			}
		case v.EmptyDir != nil, v.DownwardAPI != nil:
		default:
			out["volume "+v.Name] = true
		}
	}
	for _, c := range slices.Concat(spec.InitContainers, spec.Containers) {
		for _, e := range c.EnvFrom {
			if e.ConfigMapRef != nil {
				out["ConfigMap "+e.ConfigMapRef.Name] = true
			}
			if e.SecretRef != nil {
				out["Secret "+e.SecretRef.Name] = true
			}
		}
		for _, e := range c.Env {
			if e.ValueFrom == nil {
				continue
			}
			if r := e.ValueFrom.ConfigMapKeyRef; r != nil {
				out["ConfigMap "+r.Name] = true
			}
			if r := e.ValueFrom.SecretKeyRef; r != nil {
				out["Secret "+r.Name] = true
			}
		}
	}
	return out
}
