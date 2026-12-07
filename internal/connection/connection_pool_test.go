/*
Copyright 2021 The Kubernetes-CSI-Addons Authors.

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

package connection

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/csi-addons/spec/lib/go/identity"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// newMockClient creates a mock gRPC client for testing.
// This makes Connect() return early
func newMockClient(t *testing.T) *grpc.ClientConn {
	t.Helper()

	cc, err := grpc.NewClient("passthrough:///dummy", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("failed to create mock client: %v", err)
	}
	t.Cleanup(func() { _ = cc.Close() })

	return cc
}

func TestNewConnectionPool(t *testing.T) {
	tests := []struct {
		name string
		want *ConnectionPool
	}{
		{
			name: "Get new ConnectionPool object",
			want: &ConnectionPool{
				pool:        make(map[string]*Connection),
				rwlock:      &sync.RWMutex{},
				idleTimeout: time.Minute,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := NewConnectionPool(time.Minute)
			assert.Equal(t, tt.want, res)
		})
	}
}

func TestConnectionPool_PutGetDelete(t *testing.T) {

	t.Run(("test single Put, Get, Get without nodeID, Delete"), func(t *testing.T) {
		cp := NewConnectionPool(0)
		driverName := "example.io"
		nodeID := "one"
		key1 := "one"
		conn1 := &Connection{
			Client:       newMockClient(t),
			Capabilities: []*identity.Capability{},
			NodeID:       nodeID,
			DriverName:   driverName,
			Timeout:      0,
		}

		cp.Put(key1, conn1)

		conns, err := cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		assert.Equal(t, 1, len(conns))
		for k, v := range conns {
			if k == key1 {
				assert.Equal(t, conn1, v)
			}
		}

		// nodeID is optional
		conns, err = cp.GetByNodeID(driverName, "")
		assert.Equal(t, err, nil)
		assert.Equal(t, 1, len(conns))
		for k, v := range conns {
			if k == key1 {
				assert.Equal(t, conn1, v)
			}
		}

		// non-matching driverName
		conns, err = cp.GetByNodeID("", "")
		assert.Equal(t, err, nil)
		assert.Equal(t, 0, len(conns))

		cp.Delete(key1)

		conns, err = cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		assert.Empty(t, conns)
	})

	t.Run(("test Put with same key twice"), func(t *testing.T) {
		cp := NewConnectionPool(0)
		driverName := "example.io"
		nodeID := "one"
		key1 := "one"
		conn1 := &Connection{
			Client:       newMockClient(t),
			Capabilities: []*identity.Capability{},
			NodeID:       nodeID,
			DriverName:   driverName,
			Timeout:      0,
		}

		conn2 := &Connection{
			Client: newMockClient(t),
			Capabilities: []*identity.Capability{
				{
					Type: &identity.Capability_Service_{
						Service: &identity.Capability_Service{
							Type: 0,
						},
					},
				},
			},
			NodeID:     nodeID,
			DriverName: driverName,
			Timeout:    0,
		}

		cp.Put(key1, conn1)

		conns, err := cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		for k, v := range conns {
			if k == key1 {
				assert.Equal(t, conn1, v)
			}
		}

		cp.Put(key1, conn2)

		conns, err = cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		for k, v := range conns {
			if k == key1 {
				assert.Equal(t, conn2, v)
			}
		}

		cp.Delete(key1)

		conns, err = cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		assert.Empty(t, conns)
	})

	t.Run(("test Delete with same key twice"), func(t *testing.T) {
		cp := NewConnectionPool(0)
		driverName := "example.io"
		nodeID := "one"
		key1 := "one"
		conn1 := &Connection{
			Client:       newMockClient(t),
			Capabilities: []*identity.Capability{},
			NodeID:       nodeID,
			DriverName:   driverName,
			Timeout:      0,
		}
		cp.Put(key1, conn1)

		conns, err := cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		for k, v := range conns {
			if k == key1 {
				assert.Equal(t, conn1, v)
			}
		}

		cp.Delete(key1)
		cp.Delete(key1)

		conns, err = cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		assert.Empty(t, conns)
	})

	t.Run(("test Put after Get, verify no change in first Get variable"), func(t *testing.T) {
		cp := NewConnectionPool(0)
		driverName := "example.io"
		nodeID := "one"
		key1 := "one"
		conn1 := &Connection{
			Client:       newMockClient(t),
			Capabilities: []*identity.Capability{},
			NodeID:       nodeID,
			DriverName:   driverName,
			Timeout:      0,
		}
		cp.Put(key1, conn1)

		conns, err := cp.GetByNodeID(driverName, nodeID)
		assert.Equal(t, err, nil)
		for k, v := range conns {
			if k == key1 {
				assert.Equal(t, conn1, v)
			}
		}

		conn2 := &Connection{
			Client:       newMockClient(t),
			Capabilities: []*identity.Capability{},
			NodeID:       nodeID,
			DriverName:   driverName,
			Timeout:      1,
		}
		cp.Put(key1, conn2)
		assert.Equal(t, 1, len(conns))
		for k, v := range conns {
			if k == key1 {
				assert.Equal(t, conn1, v)
			}
		}
	})
}

func TestConnectionPool_GetOrConnect(t *testing.T) {
	caps := []*identity.Capability{
		{
			Type: &identity.Capability_Service_{
				Service: &identity.Capability_Service{
					Type: identity.Capability_Service_CONTROLLER_SERVICE,
				},
			},
		},
	}

	t.Run("creates new connection when pool is empty", func(t *testing.T) {
		addr, cleanup := setupMockGRPCServer(t, caps)
		defer cleanup()

		cp := NewConnectionPool(0)
		conn, err := cp.GetOrCreateNew(context.Background(), "key1", addr, "node1", "driver1", "ns1", "node1", "pod1", false)
		assert.NoError(t, err)
		assert.NotNil(t, conn)
		assert.Equal(t, "node1", conn.NodeID)
		assert.Equal(t, "driver1", conn.DriverName)
		assert.Equal(t, "pod1", conn.PodName)

		assert.Same(t, conn, cp.GetByKey("key1"))
	})

	t.Run("reuses healthy connection with same endpoint", func(t *testing.T) {
		addr, cleanup := setupMockGRPCServer(t, caps)
		defer cleanup()

		cp := NewConnectionPool(0)
		conn1, err := cp.GetOrCreateNew(context.Background(), "key1", addr, "node1", "driver1", "ns1", "node1", "pod1", false)
		assert.NoError(t, err)

		conn2, err := cp.GetOrCreateNew(context.Background(), "key1", addr, "node1", "driver1", "ns1", "node1", "pod1", false)
		assert.NoError(t, err)
		assert.Same(t, conn1, conn2)
	})

	t.Run("creates new connection when endpoint changes", func(t *testing.T) {
		addr1, cleanup1 := setupMockGRPCServer(t, caps)
		defer cleanup1()
		addr2, cleanup2 := setupMockGRPCServer(t, caps)
		defer cleanup2()

		cp := NewConnectionPool(0)
		conn1, err := cp.GetOrCreateNew(context.Background(), "key1", addr1, "node1", "driver1", "ns1", "node1", "pod1", false)
		assert.NoError(t, err)

		conn2, err := cp.GetOrCreateNew(context.Background(), "key1", addr2, "node1", "driver1", "ns1", "node1", "pod1", false)
		assert.NoError(t, err)
		assert.NotSame(t, conn1, conn2)
		assert.Equal(t, addr2, conn2.Endpoint())
	})

	t.Run("reconnects when existing connection is unhealthy", func(t *testing.T) {
		addr, cleanup := setupMockGRPCServer(t, caps)
		defer cleanup()

		cp := NewConnectionPool(0)
		conn, err := cp.GetOrCreateNew(context.Background(), "key1", addr, "node1", "driver1", "ns1", "node1", "pod1", false)
		assert.NoError(t, err)

		oldClient := conn.Client
		_ = oldClient.Close()

		conn2, err := cp.GetOrCreateNew(context.Background(), "key1", addr, "node1", "driver1", "ns1", "node1", "pod1", false)
		assert.NoError(t, err)
		assert.Same(t, conn, conn2, "should reuse the same Connection object")
		assert.NotSame(t, oldClient, conn2.Client, "should have a new underlying gRPC client")
	})
}

func TestConnectionPool_getByDriverName(t *testing.T) {
	mockClient := newMockClient(t)

	type fields struct {
		pool   map[string]*Connection
		rwlock *sync.RWMutex
	}
	type args struct {
		driverName string
	}
	tests := []struct {
		name   string
		fields fields
		args   args
		want   map[string]*Connection
	}{
		{
			name: "matching driverName present",
			fields: fields{
				pool: map[string]*Connection{
					"one": {
						Client:     mockClient,
						DriverName: "driver-1",
					},
					"two": {
						Client:     mockClient,
						DriverName: "driver-2",
					},
					"three": {
						Client:     mockClient,
						DriverName: "driver-1",
					},
				},
				rwlock: &sync.RWMutex{},
			},
			args: args{
				driverName: "driver-1",
			},
			want: map[string]*Connection{
				"one": {
					Client:     mockClient,
					DriverName: "driver-1",
				},
				"three": {
					Client:     mockClient,
					DriverName: "driver-1",
				},
			},
		},
		{
			name: "matching driverName absent",
			fields: fields{
				pool: map[string]*Connection{
					"one": {
						Client:     mockClient,
						DriverName: "driver-1",
					},
					"two": {
						Client:     mockClient,
						DriverName: "driver-2",
					},
				},
				rwlock: &sync.RWMutex{},
			},
			args: args{
				driverName: "driver-3",
			},
			want: map[string]*Connection{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cp := &ConnectionPool{
				pool:   tt.fields.pool,
				rwlock: tt.fields.rwlock,
			}
			res, err := cp.getByDriverName(tt.args.driverName)
			assert.Equal(t, err, nil)
			assert.Equal(t, tt.want, res)
		})
	}
}

func TestConnectionPool_GetByCSIAddonsNode(t *testing.T) {
	mockClient := newMockClient(t)
	cp := &ConnectionPool{
		pool: map[string]*Connection{
			"ns/pod-a":    {Client: mockClient, Namespace: "ns", Name: "node-1"},
			"ns/pod-b":    {Client: mockClient, Namespace: "ns", Name: "node-1"},
			"ns/pod-c":    {Client: mockClient, Namespace: "ns", Name: "node-2"},
			"other/pod-a": {Client: mockClient, Namespace: "other", Name: "node-1"},
		},
		rwlock: &sync.RWMutex{},
	}

	res := cp.GetByCSIAddonsNode("ns", "node-1")
	assert.Equal(t, map[string]*Connection{
		"ns/pod-a": cp.pool["ns/pod-a"],
		"ns/pod-b": cp.pool["ns/pod-b"],
	}, res)
	assert.Empty(t, cp.GetByCSIAddonsNode("ns", "node-3"))
}
