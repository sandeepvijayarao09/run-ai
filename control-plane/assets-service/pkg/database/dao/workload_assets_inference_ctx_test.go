/*
 * SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
 * SPDX-License-Identifier: Apache-2.0
 */

package dao

import (
	"context"
	"net/http"
	"testing"

	"github.com/dsx-ai-factory/run-ai/control-plane/assets-service/pkg/database/dbmodel"
	clusterService "github.com/dsx-ai-factory/run-ai/control-plane/cluster-service/pkg/client/generated"
	"github.com/dsx-ai-factory/run-ai/runai-application-packages/datastructs"
	"github.com/dsx-ai-factory/run-ai/runai-cluster/common/cluster-capabilities/clients/cluster"
	"github.com/stretchr/testify/require"
)

type callerKey struct{}

// ctxRecordingClusterClient records the context the capability check passes to cluster-service, and fails the
// call when that context is already done, as a real HTTP client would.
type ctxRecordingClusterClient struct {
	version string
	got     context.Context
}

func (c *ctxRecordingClusterClient) Client() cluster.ClientInterface { return c }

func (c *ctxRecordingClusterClient) GetClusterInternal(ctx context.Context, clusterId string) (*clusterService.DisplayedCluster, *clusterService.Error) {
	c.got = ctx
	if err := ctx.Err(); err != nil {
		return nil, &clusterService.Error{Code: http.StatusServiceUnavailable, Message: err.Error()}
	}
	result := &clusterService.DisplayedCluster{Uuid: clusterId}
	result.Version.Set(&c.version)
	return result, nil
}

func (c *ctxRecordingClusterClient) GetClusterByUuid(ctx context.Context, clusterId string) (*clusterService.DisplayedCluster, *clusterService.Error) {
	return c.GetClusterInternal(ctx, clusterId)
}

func (c *ctxRecordingClusterClient) GetClusterMinimalDataById(context.Context, string) (*clusterService.ClustersMinimalData, *clusterService.Error) {
	return nil, &clusterService.Error{Code: http.StatusNotImplemented}
}

func validateInferenceWorkloadVolume(t *testing.T, ctx context.Context, clusterId string) (*ctxRecordingClusterClient, int, string) {
	t.Helper()
	previous := cluster.Get()
	t.Cleanup(func() { cluster.SetMock(previous) })
	client := &ctxRecordingClusterClient{version: "2.19.0"}
	cluster.SetMock(client)
	assetMetaById := dbmodel.AssetIdToMetaMap{}
	apiErr := validateContainedAssetsForInferenceWorkload(ctx, &clusterId, nil, datastructs.NewSet("wv-1"), &assetMetaById)
	if apiErr == nil {
		return client, 0, ""
	}
	return client, int(apiErr.Code), apiErr.Message
}

func TestInferenceWorkloadVolumeCheckUsesCallerContext(t *testing.T) {
	ctx := context.WithValue(context.Background(), callerKey{}, "caller")

	client, code, message := validateInferenceWorkloadVolume(t, ctx, "inference-ctx-cluster-1")

	require.NotNil(t, client.got)
	require.Equal(t, "caller", client.got.Value(callerKey{}), "the capability check must receive the caller's context")
	require.Equal(t, http.StatusBadRequest, code)
	require.Contains(t, message, "cannot use workload volumes in this cluster version")
}

func TestInferenceWorkloadVolumeCheckStopsWhenCallerIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	client, code, _ := validateInferenceWorkloadVolume(t, ctx, "inference-ctx-cluster-2")

	require.NotNil(t, client.got)
	require.ErrorIs(t, client.got.Err(), context.Canceled)
	require.Equal(t, http.StatusInternalServerError, code)
}
