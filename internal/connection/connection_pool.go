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
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/csi-addons/kubernetes-csi-addons/internal/util"

	coordination "k8s.io/api/coordination/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const failedToReconnectFmtStr = "failed to reconnect an inactive connection due to error: %w"

//+kubebuilder:rbac:groups=coordination.k8s.io,resources=leases,verbs=get;list;watch

// ConnectionPool consists of map of Connection objects and
// methods Put, Get & Delete which operates with required rw locks
// to ensure consistency.
// CSIAddonsNode controller will use Put and Delete methods whereas
// other controllers will make use of Get to choose and connect to sidecar.
type ConnectionPool struct {
	pool        map[string]*Connection
	rwlock      *sync.RWMutex
	idleTimeout time.Duration
}

// NewConnectionPool initializes and returns ConnectionPool object. The
// idleTimeout is applied to connections that are created by the pool.
func NewConnectionPool(idleTimeout time.Duration) *ConnectionPool {
	return &ConnectionPool{
		pool:        make(map[string]*Connection),
		rwlock:      &sync.RWMutex{},
		idleTimeout: idleTimeout,
	}
}

// GetByKey returns the connection for the given key, or nil if not found.
func (cp *ConnectionPool) GetByKey(key string) *Connection {
	cp.rwlock.RLock()
	defer cp.rwlock.RUnlock()

	return cp.pool[key]
}

// GetOrCreateNew returns an existing healthy connection for the given key if the
// endpoint matches, otherwise it creates a new connection and stores it in the pool.
// Old connection (if any) is closed when replaced by calling Put().
func (cp *ConnectionPool) GetOrCreateNew(ctx context.Context, key, endpoint, nodeID, driverName, namespace, name, podName string, enableAuth bool) (*Connection, error) {
	cp.rwlock.RLock()
	existing := cp.pool[key]
	cp.rwlock.RUnlock()

	// If a connection exists for the same endpoint
	if existing != nil && existing.Endpoint() == endpoint {
		// Check if it is actually healthy by calling Connect(), err will be nil
		if err := existing.Connect(); err == nil {
			return existing, nil
		}
	}

	// We need to create a new connection
	conn, err := NewConnection(ctx, endpoint, nodeID, driverName, namespace, name, podName, enableAuth, cp.idleTimeout)
	if err != nil {
		return nil, err
	}

	// Put it in the pool
	cp.Put(key, conn)

	return conn, nil
}

// Put adds connection object into map.
func (cp *ConnectionPool) Put(key string, conn *Connection) {
	cp.rwlock.Lock()
	defer cp.rwlock.Unlock()

	oldConn, ok := cp.pool[key]
	if ok {
		err := oldConn.Close()
		if err != nil {
			log.Printf("warning: failed to close old connection: %v", err)
		}
	}

	cp.pool[key] = conn
}

// Delete deletes connection object corresponding to given key.
func (cp *ConnectionPool) Delete(key string) {
	cp.rwlock.Lock()
	defer cp.rwlock.Unlock()

	conn, ok := cp.pool[key]
	if ok {
		err := conn.Close()
		if err != nil {
			log.Printf("warning: failed to close deleted connection: %v", err)
		}
	}

	delete(cp.pool, key)
}

// getByDriverName returns map of connections filtered by driverName. This function
// must be called with read lock held.
func (cp *ConnectionPool) getByDriverName(driverName string) (map[string]*Connection, error) {
	newPool := make(map[string]*Connection)
	for k, v := range cp.pool {
		if v.DriverName != driverName {
			continue
		}
		if err := v.Connect(); err != nil {
			return nil, fmt.Errorf(failedToReconnectFmtStr, err)
		}
		newPool[k] = v
	}

	return newPool, nil
}

// GetByCSIAddonsNode returns the connections stored for the CSIAddonsNode with
// the given namespace and name, keyed by their connection pool key.
func (cp *ConnectionPool) GetByCSIAddonsNode(namespace, name string) map[string]*Connection {
	cp.rwlock.RLock()
	defer cp.rwlock.RUnlock()

	result := make(map[string]*Connection, len(cp.pool))
	for k, v := range cp.pool {
		if v.Namespace == namespace && v.Name == name {
			result[k] = v
		}
	}

	return result
}

// GetByNodeID returns map of connections, filtered with given driverName and optional nodeID.
func (cp *ConnectionPool) GetByNodeID(driverName, nodeID string) (map[string]*Connection, error) {
	cp.rwlock.RLock()
	defer cp.rwlock.RUnlock()

	pool, err := cp.getByDriverName(driverName)
	if err != nil {
		return nil, err
	}
	result := make(map[string]*Connection)
	for k, v := range pool {
		// since nodeID is options,check only if it is not empty
		if nodeID != "" && v.NodeID != nodeID {
			continue
		}
		// We may skip this one as the validation is done in `getByDriverName` as well
		// But since this is just checking a boolean, leaving it as-is is fine too.
		if err = v.Connect(); err != nil {
			return nil, fmt.Errorf(failedToReconnectFmtStr, err)
		}
		result[k] = v
	}

	return result, nil
}

// getNamespaceByDriverName loops through the connections in the pool and
// returns the Namespace of the first connection that matches the driverName.
func (cp *ConnectionPool) getNamespaceByDriverName(driverName string) (string, error) {
	cp.rwlock.RLock()
	defer cp.rwlock.RUnlock()

	for _, conn := range cp.pool {
		if conn.DriverName != driverName {
			continue
		}

		return conn.Namespace, nil
	}

	// should be impossible to get here, all Connections have a Namespace
	return "", fmt.Errorf("failed to find the namespace where driver %q is running", driverName)
}

// GetLeaderByDriver finds the holder of the lease for the driver, and returns
// the connection to that particular CSI-Addons sidecar.
func (cp *ConnectionPool) GetLeaderByDriver(ctx context.Context, reconciler client.Client, driverName string) (*Connection, error) {
	// detect the Namespace where the driver is deployed
	ns, err := cp.getNamespaceByDriverName(driverName)
	if err != nil {
		return nil, err
	}

	// get the Lease for the driver
	leaseName := util.NormalizeLeaseName(driverName) + "-csi-addons"
	var lease coordination.Lease
	err = reconciler.Get(
		ctx,
		client.ObjectKey{
			Namespace: ns,
			Name:      leaseName,
		},
		&lease)
	if err != nil {
		return nil, fmt.Errorf("no leader found for driver %q: %w", driverName, err)
	} else if lease.Spec.HolderIdentity == nil || *lease.Spec.HolderIdentity == "" {
		return nil, fmt.Errorf("lease %q for driver %q does not have a leader", leaseName, driverName)
	}

	// get the connection for the leader
	key := lease.Namespace + "/" + *lease.Spec.HolderIdentity

	cp.rwlock.RLock()
	defer cp.rwlock.RUnlock()

	conn, ok := cp.pool[key]
	if !ok {
		return nil, fmt.Errorf("no connection with key %q found for driver %q", key, driverName)
	}

	if err = conn.Connect(); err != nil {
		return nil, fmt.Errorf(failedToReconnectFmtStr, err)
	}

	return conn, nil
}
