package validation

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/safety"
)

const fileDriver = "file.csi.azure.com"

// requestedVolume returns the claim behind the volume a customer wants to share.
func (t Target) requestedVolume(ctx context.Context, name string) (*kubernetes.Volume, error) {
	w := t.Scenario.Spec.Workload
	all, err := kubernetes.WorkloadVolumes(ctx, t.Kube, w.Namespace, w.Deployment)
	for i := range all {
		if all[i].Name == name {
			return &all[i], err
		}
	}
	return nil, err
}

// sharedVolume passes when all replicas write to one Azure file share.
func sharedVolume(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	v, err := t.requestedVolume(ctx, p.Volume)
	if err != nil {
		return verdict{}, err
	}
	if v == nil {
		return fail("The application's folder is not on a persistent volume claim.", "volume "+p.Volume)
	}
	name := "claim " + v.Claim.Name
	size := v.Claim.Status.Capacity[corev1.ResourceStorage]
	switch {
	case v.Claim.Status.Phase != corev1.ClaimBound || v.Volume == nil:
		return fail("The storage claim is not bound to a volume. If you just created it, wait a moment and check again.", name)
	case v.Volume.Spec.CSI == nil || v.Volume.Spec.CSI.Driver != fileDriver:
		return fail("The volume is not an Azure file share.", name)
	case !slices.Contains(v.Claim.Spec.AccessModes, corev1.ReadWriteMany):
		return fail("The claim does not let several nodes write at the same time.", name)
	case size.Value() < int64(p.MinGiB)<<30:
		return fail("The volume is smaller than requested.", name+" has "+size.String())
	}
	return pass("All replicas use one Azure file share.", name+", "+size.String())
}

// volumeRetained passes when the data outlives its claim.
func volumeRetained(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	v, err := t.requestedVolume(ctx, p.Volume)
	if err != nil {
		return verdict{}, err
	}
	if v == nil || v.Volume == nil {
		return fail("The application's folder is not on a persistent volume.", "volume "+p.Volume)
	}
	policy := v.Volume.Spec.PersistentVolumeReclaimPolicy
	if policy != corev1.PersistentVolumeReclaimRetain {
		return fail("The documents would be deleted together with the claim.", "volume "+v.Volume.Name+": "+string(policy))
	}
	return pass("The documents stay when the claim is deleted.", "volume "+v.Volume.Name)
}

// upgradeChannels passes when the cluster follows the requested automatic updates.
func upgradeChannels(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	u := k.Properties.AutoUpgrade
	evidence := []string{"Kubernetes: " + orNone(u.Channel), "node images: " + orNone(u.NodeOSChannel)}
	if !strings.EqualFold(u.Channel, p.Channel) || !strings.EqualFold(u.NodeOSChannel, p.NodeChannel) {
		return fail("The cluster does not follow the requested kinds of automatic updates.", evidence...)
	}
	return pass("The cluster follows the requested automatic updates.", evidence...)
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// maintenanceWindow passes when a schedule gives exactly the requested weekly
// window, in whichever time zone it is written.
func maintenanceWindow(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	all, err := azure.MaintenanceWindows(ctx, t.Azure, t.Outputs.AKS.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	w, ok := all[strings.ToLower(p.Schedule)]
	if !ok {
		return fail("There is no maintenance schedule for these updates.", "expected "+p.Schedule)
	}
	want, err := azure.WeekMinute(p.Day, p.Start, p.UTCOffset)
	if err != nil {
		return verdict{}, err
	}
	if w.Schedule.Weekly == nil {
		return fail("The maintenance schedule is not weekly.", p.Schedule)
	}
	evidence := fmt.Sprintf("%s: every %d week(s) on %s at %s, UTC%s, for %d hours", p.Schedule, w.Schedule.Weekly.Interval, w.Schedule.Weekly.Day, w.StartTime, w.UTCOffset, w.Hours)
	got, err := azure.WeekMinute(w.Schedule.Weekly.Day, w.StartTime, w.UTCOffset)
	if err != nil {
		return verdict{}, err
	}
	if got != want || w.Hours != p.Hours || w.Schedule.Weekly.Interval != 1 {
		return fail("The maintenance window is not the one that was requested.", evidence)
	}
	return pass("Updates start only in the requested window.", evidence)
}

// published returns the Services in the application's namespace that have an
// address outside the cluster.
func (t Target) published(ctx context.Context) ([]corev1.Service, error) {
	all, err := t.Kube.CoreV1().Services(t.Scenario.Spec.Workload.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all.Items, func(s corev1.Service) bool { return s.Spec.Type != corev1.ServiceTypeLoadBalancer }), nil
}

// publicAddress passes when the application is served on a public address that the
// customer owns, so that it survives the Service.
func publicAddress(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	owned, err := azure.PublicAddresses(ctx, t.Azure, safety.ResourceGroupID(t.Outputs.SubscriptionID, t.Outputs.ResourceGroupName))
	if err != nil {
		return verdict{}, err
	}
	deadline := time.Now().Add(p.Timeout())
	for {
		v, done, err := t.servedOn(ctx, owned, int32(p.Port)) //nolint:gosec // at most 65535, by schema
		if err != nil || done || !time.Now().Before(deadline) {
			return v, err
		}
		select {
		case <-ctx.Done():
			return verdict{}, ctx.Err()
		case <-time.After(kubernetes.PollInterval):
		}
	}
}

// servedOn is one look at the published Services; done is false while Azure may
// still be assigning an address.
func (t Target) servedOn(ctx context.Context, owned []azure.PublicAddress, port int32) (v verdict, done bool, err error) {
	services, err := t.published(ctx)
	if err != nil {
		return verdict{}, true, err
	}
	w := t.Scenario.Spec.Workload
	v = verdict{Fail, "The application is not published through a load balancer.", nil}
	done = true
	for _, s := range services {
		reaches, err := kubernetes.ServiceReaches(ctx, t.Kube, &s, w.Deployment, port)
		if err != nil {
			return verdict{}, true, err
		}
		name := "service " + s.Name
		if !reaches {
			v = verdict{Fail, fmt.Sprintf("A load balancer exists, but it does not lead port %d to the application.", port), []string{name}}
			continue
		}
		ingress := s.Status.LoadBalancer.Ingress
		if len(ingress) == 0 || ingress[0].IP == "" {
			return verdict{Fail, "The load balancer has no address yet. If this lasts, the events of the Service tell why.", []string{name}}, false, nil
		}
		ip := ingress[0].IP
		for _, a := range owned {
			if a.Properties.Address == ip && strings.EqualFold(a.Properties.Allocation, "Static") {
				return verdict{Pass, "The application is published on an address of the customer.", []string{name, "address " + ip + " is " + a.Name}}, true, nil
			}
		}
		v = verdict{Fail, "The published address does not belong to the customer's resource group and would disappear with the Service.", []string{name, "address " + ip}}
	}
	return v, done, nil
}

// Annotations with which a Service lets others in.
const (
	allowedRanges = "service.beta.kubernetes.io/azure-allowed-ip-ranges"
	allowedTags   = "service.beta.kubernetes.io/azure-allowed-service-tags"
)

// sourceRanges passes when only the requested network can reach the published
// Services. Single addresses may be added, so that a learner can test.
func sourceRanges(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	want, err := netip.ParsePrefix(p.CIDR)
	if err != nil {
		return verdict{}, err
	}
	services, err := t.published(ctx)
	if err != nil {
		return verdict{}, err
	}
	if len(services) == 0 {
		return fail("The application is not published through a load balancer.")
	}
	var evidence []string
	for _, s := range services {
		if tags := s.Annotations[allowedTags]; tags != "" {
			return fail("The load balancer lets whole Azure services in.", "service "+s.Name, tags)
		}
		ranges := slices.Clone(s.Spec.LoadBalancerSourceRanges)
		for r := range strings.SplitSeq(s.Annotations[allowedRanges], ",") {
			if strings.TrimSpace(r) != "" {
				ranges = append(ranges, r)
			}
		}
		if len(ranges) == 0 {
			return fail("The load balancer accepts traffic from the whole internet.", "service "+s.Name)
		}
		found := false
		for _, r := range ranges {
			got, err := netip.ParsePrefix(strings.TrimSpace(r))
			switch {
			case err == nil && got.Masked() == want.Masked():
				found = true
			case err != nil || !got.IsSingleIP():
				return fail("The load balancer accepts a range that was not requested.", "service "+s.Name, r)
			}
		}
		if !found {
			return fail("The requested network has no access.", append([]string{"service " + s.Name}, ranges...)...)
		}
		evidence = append(evidence, "service "+s.Name+": "+strings.Join(ranges, ", "))
	}
	return pass("Only the requested network has access.", evidence...)
}
