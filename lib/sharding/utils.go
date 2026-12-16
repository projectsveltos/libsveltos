/*
Copyright 2023. projectsveltos.io. All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package sharding

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
)

// Sharding can be used to to horizontal scale sveltos.
// When sharding is used, there will be:
// - One deployment with shard-key argument not set.
// - Zero or more deployments with shard-key argument set.
// A cluster with shardAnnotation will only be managed by
// the corresponding deployment with matching shard-key.
// A cluster with no shardAnnotation will only be managed by
// the deployment started with no shard-key arg.

// IsShardAMatch returns true if a cluster is a shard match.
func IsShardAMatch(shardKey string, cluster client.Object) bool {
	annotations := cluster.GetAnnotations()
	if len(annotations) == 0 {
		// A cluster with no ShardAnnotation is only managed by
		// deployment started with no shard-key arg.
		return shardKey == ""
	}

	v, ok := annotations[libsveltosv1beta1.ShardAnnotation]
	if !ok {
		// A cluster with no ShardAnnotation is only managed by
		// deployment started with no shard-key arg.
		return shardKey == ""
	}

	return v == shardKey
}

// When sharding is used, each cluster at any point of time
// it has none or a shard key.
// It is sometimes necessary to keep track of cluster shard
// being modified. For instance, with respect to add-on and application
// deployment, each addon-controller keeps in memory information
// of which clusterSummary instance is managing an helm chart in a given
// cluster.
// If cluster shard is changed, the new addon-controller will have to detect
// it and rebuild the in-memory information.
// A ConfigMap is used for that. Following methods need to be used by
// any sveltos controller that wants to track this information

// RegisterClusterShard register a cluster,shard pair.
// feature is a string representing the entity requesting the tracking.
// component indicates the sveltos component requesting it.
// returns a bool indicating whether the cluster:shard pair has changed and an error
// if any occurred
func RegisterClusterShard(ctx context.Context, c client.Client, component libsveltosv1beta1.Component,
	sveltosNamespace, feature, shard, clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType) (bool, error) {

	cm, err := getConfigMap(ctx, c, component, sveltosNamespace, feature)
	if err != nil {
		return false, err
	}

	clusterId := fmt.Sprintf("%s-%s-%s", clusterType, clusterNamespace, clusterName)
	currentShard, ok := cm.Data[clusterId]
	if !ok {
		// First time we track cluster:shard pair
		return false, setClusterShard(ctx, c, cm, clusterId, shard)
	}

	if currentShard != shard {
		// Cluster shard has changed
		return true, setClusterShard(ctx, c, cm, clusterId, shard)
	}

	// Cluster shard has not changed
	return false, nil
}

// UnregisterClusterShard removes the cluster entry from the shard-tracking ConfigMap.
// Call this when a cluster is fully deleted so stale entries do not accumulate.
func UnregisterClusterShard(ctx context.Context, c client.Client, component libsveltosv1beta1.Component,
	sveltosNamespace, feature, clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType) error {

	cm, err := getConfigMap(ctx, c, component, sveltosNamespace, feature)
	if err != nil {
		return err
	}

	if cm.Data == nil {
		return nil
	}

	clusterId := fmt.Sprintf("%s-%s-%s", clusterType, clusterNamespace, clusterName)
	if _, ok := cm.Data[clusterId]; !ok {
		return nil
	}

	return removeClusterShard(ctx, c, cm, clusterId)
}

const (
	configMapName = "clustersharding"
)

func getConfigMapName(component libsveltosv1beta1.Component, feature string) string {
	return fmt.Sprintf("%s-%s-%s", configMapName,
		strings.ToLower(string(component)),
		strings.ToLower(feature))
}

func getConfigMap(ctx context.Context, c client.Client, component libsveltosv1beta1.Component,
	sveltosNamespace, feature string) (*corev1.ConfigMap, error) {

	cm := &corev1.ConfigMap{}
	name := getConfigMapName(component, feature)

	err := c.Get(ctx, types.NamespacedName{Namespace: sveltosNamespace, Name: name}, cm)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return createConfigMap(ctx, c, component, sveltosNamespace, feature)
		}
		return nil, err
	}

	return cm, nil
}

func createConfigMap(ctx context.Context, c client.Client, component libsveltosv1beta1.Component,
	sveltosNamespace, feature string) (*corev1.ConfigMap, error) {

	name := getConfigMapName(component, feature)
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: sveltosNamespace,
			Name:      name,
		},
	}

	err := c.Create(ctx, cm)
	if apierrors.IsAlreadyExists(err) {
		// Another worker created it in the meantime. That is not a failure: use that one.
		err = c.Get(ctx, types.NamespacedName{Namespace: sveltosNamespace, Name: name}, cm)
	}

	return cm, err
}

// setClusterShard records the shard of a cluster in the ConfigMap.
// Only the entry of this cluster is sent, as a merge patch. The ConfigMap is shared by all the workers,
// each tracking a different cluster. An Update would carry the resourceVersion read earlier and fail
// with a conflict whenever any other worker changed the ConfigMap in between. A patch is applied by the
// API server to the current object, so concurrent changes to other entries are never lost nor rejected.
func setClusterShard(ctx context.Context, c client.Client, cm *corev1.ConfigMap,
	clusterId, shard string) error {

	return patchClusterShardEntry(ctx, c, cm, clusterId, &shard)
}

// removeClusterShard removes the entry of a cluster from the ConfigMap, with a merge patch for the reasons
// given in setClusterShard. Removing an entry that is already gone is not an error.
func removeClusterShard(ctx context.Context, c client.Client, cm *corev1.ConfigMap, clusterId string) error {
	return patchClusterShardEntry(ctx, c, cm, clusterId, nil)
}

// patchClusterShardEntry sets (shard not nil) or removes (shard nil) one entry of the ConfigMap.
// The patch is built by hand and not computed with client.MergeFrom. MergeFrom diffs what was read
// against the modified object: if the entry removed was the last one seen, Data becomes empty, is
// omitted from the JSON, and the diff is {"data":null}, which would also delete the entries other
// workers added after the read.
func patchClusterShardEntry(ctx context.Context, c client.Client, cm *corev1.ConfigMap,
	clusterId string, shard *string) error {

	// In a JSON merge patch a null value removes the key
	patch := map[string]map[string]*string{
		"data": {clusterId: shard},
	}
	patchData, err := json.Marshal(patch)
	if err != nil {
		return err
	}

	return c.Patch(ctx, cm, client.RawPatch(types.MergePatchType, patchData))
}
