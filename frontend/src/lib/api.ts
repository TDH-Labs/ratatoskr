/**
 * Ratatoskr API Client
 * Strongly-typed interface to the Flask backend
 */

// =============================================================================
// TYPE DEFINITIONS
// =============================================================================

export interface ApiStatus {
  status: string;
  yggdrasil_socket: 'connected' | 'disconnected';
  socket_path: string;
  socket_exists: boolean;
  socket_responsive: boolean;
  backend_version: string;
}

export interface NodeInfo {
  address: string;
  key: string;
  subnet: string;
  routing_entries?: number;
  build_name?: string;
  build_version?: string;
}

export interface Peer {
  uri?: string;
  address: string;
  key: string;
  port: number;
  uptime: number;
  up?: boolean;
  inbound?: boolean;
  bytes_sent?: number;
  bytes_recv?: number;
  latency_ms?: number;
}

export interface PeersResponse {
  peers: Peer[];
}

export interface InviteResponse {
  qr_code: string; // Base64 data URI
  peering_string: string;
  address: string;
  ygg_address?: string;
  source?: string;
  note?: string | null;
}

export interface BootstrapResponse {
  status: 'bootstrapped';
  peers_added: string[];
  failures: { uri: string; error: string }[];
}

export interface PeerMutationResponse {
  status: string;
  uri: string;
  persisted: boolean;
}

export interface ExitNodeStatus {
  enabled: boolean;
  forwarding: boolean;
  interface: string;
  advertised_prefix: string;
  saved_intent: boolean;
}

export interface ExitNodeResponse extends ExitNodeStatus {
  status: 'exit_node_updated';
}

export interface Device {
  name: string;
  address: string;
  notes: string;
  added: string;
  online?: boolean | null;
  latency_ms?: number | null;
}

export interface DevicesResponse {
  devices: Device[];
}

export interface ClientExitStatus {
  enabled: boolean;
  exit_address: string | null;
  prefix: string;
  interface: string;
}

export interface NetworkMember {
  name: string;
  ygg_address: string;
  node_key: string;
  role: string;
  added: string;
}

export interface PendingRequest {
  name: string;
  ygg_address: string;
  node_key: string;
  requested: string;
}

export interface NetworkStatus {
  role: 'none' | 'owner' | 'member';
  network_id: string | null;
  fingerprint: string | null;
  member_count: number;
  members: NetworkMember[];
  roster_version: number;
  enforcement: boolean;
  pending?: PendingRequest[];
  owner_address?: string;
  joined_pending?: boolean;
  private_mode?: boolean;
  firewall: { enforced: boolean; interface: string; chain: string };
}

export interface NetworkInvite {
  network_id: string;
  owner_address: string;
  fingerprint: string;
  peering_string: string;
  qr_code: string; // Base64 PNG data URI encoding {network_id,owner_address,peering_string}
  note?: string | null;
}

export interface ApiError {
  error: string;
}

// =============================================================================
// API CLIENT
// =============================================================================

// By default the UI talks to the same origin that served it (the node's own
// loopback/LAN address). A remote-control client (e.g. a phone) can instead
// point at a node over the mesh by storing a base URL + bearer token; see
// getRemoteConfig / setRemoteConfig below.
//
// STORAGE CHOICE (reviewed, deliberate): the token lives in localStorage, so
// it is readable by any script running in this origin. That is a real
// blast-radius amplifier IF an XSS is ever introduced — there is no sink today
// (all mesh-supplied data is rendered as escaped JSX), but the CSP has to carry
// script-src 'unsafe-inline' for Next's static-export hydration, so CSP would
// not stop an injected inline script either.
//
// It is kept in localStorage anyway because this is an installable PWA whose
// whole point is to administer a node from a phone: sessionStorage would force
// re-pairing on every app launch. The compensating control is server-side —
// tokens are bound to the enrolled device's Yggdrasil address (internal/admins),
// so a stolen token is inert unless the thief also controls that node's key,
// and revocation is immediate and loopback-only.
//
// If that trade is ever judged wrong, the fix is an in-memory token plus an
// explicit "remember this node" opt-in, not a silent switch to sessionStorage.
const REMOTE_BASE_KEY = 'ratatoskr.remote.baseUrl';
const REMOTE_TOKEN_KEY = 'ratatoskr.remote.token';
// Fired whenever setRemoteConfig() changes the stored config. A plain
// storage event only reaches OTHER tabs, not the tab that made the change, so
// same-tab listeners (e.g. the persistent RemoteBanner, which doesn't remount
// on client-side route changes) need this to stay in sync.
const REMOTE_CONFIG_EVENT = 'ratatoskr:remote-config-changed';

export interface RemoteConfig {
  baseUrl: string; // '' means same-origin (the local node)
  token: string;
}

export function getRemoteConfig(): RemoteConfig {
  if (typeof window === 'undefined') return { baseUrl: '', token: '' };
  return {
    baseUrl: window.localStorage.getItem(REMOTE_BASE_KEY) || '',
    token: window.localStorage.getItem(REMOTE_TOKEN_KEY) || '',
  };
}

export function setRemoteConfig(baseUrl: string, token: string): void {
  if (typeof window === 'undefined') return;
  const base = (baseUrl || '').trim().replace(/\/+$/, '');
  if (base) window.localStorage.setItem(REMOTE_BASE_KEY, base);
  else window.localStorage.removeItem(REMOTE_BASE_KEY);
  if (token) window.localStorage.setItem(REMOTE_TOKEN_KEY, token);
  else window.localStorage.removeItem(REMOTE_TOKEN_KEY);
  window.dispatchEvent(new Event(REMOTE_CONFIG_EVENT));
}

/** Subscribes to remote-config changes made via setRemoteConfig() in this tab.
 * Returns an unsubscribe function. */
export function onRemoteConfigChange(callback: () => void): () => void {
  if (typeof window === 'undefined') return () => {};
  window.addEventListener(REMOTE_CONFIG_EVENT, callback);
  return () => window.removeEventListener(REMOTE_CONFIG_EVENT, callback);
}

/**
 * Generic fetch wrapper with error handling and TypeScript support.
 * Routes to the configured remote node (with its bearer token) when set,
 * otherwise to the same-origin local node.
 */
export async function fetchAPI<T>(
  endpoint: string,
  options?: RequestInit
): Promise<T> {
  const { baseUrl, token } = getRemoteConfig();
  const url = `${baseUrl}/api${endpoint}`;

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options?.headers as Record<string, string> | undefined),
  };
  if (token) headers['Authorization'] = `Bearer ${token}`;

  try {
    const response = await fetch(url, {
      ...options,
      headers,
    });
    
    const data = await response.json();
    
    if (!response.ok) {
      // API returned an error
      const error = data as ApiError;
      throw new Error(error.error || `HTTP ${response.status}: ${response.statusText}`);
    }
    
    return data as T;
  } catch (error) {
    if (error instanceof Error) {
      throw error;
    }
    throw new Error('Unknown error occurred');
  }
}

// =============================================================================
// API METHODS
// =============================================================================

/**
 * Get backend and Yggdrasil socket status
 */
export async function getStatus(): Promise<ApiStatus> {
  return fetchAPI<ApiStatus>('/status');
}

/**
 * Get node information (address, key, coords, subnet)
 */
export async function getNodeInfo(): Promise<NodeInfo> {
  return fetchAPI<NodeInfo>('/self');
}

/**
 * Get list of connected peers
 */
export async function getPeers(): Promise<PeersResponse> {
  return fetchAPI<PeersResponse>('/peers');
}

/**
 * Generate invite QR code for peering
 */
export async function getInvite(): Promise<InviteResponse> {
  return fetchAPI<InviteResponse>('/invite');
}

/**
 * Add a peer at runtime (and persist it to config)
 */
export async function addPeer(uri: string): Promise<PeerMutationResponse> {
  return fetchAPI<PeerMutationResponse>('/peers', {
    method: 'POST',
    body: JSON.stringify({ uri }),
  });
}

/**
 * Remove a peer at runtime (and from config)
 */
export async function removePeer(uri: string): Promise<PeerMutationResponse> {
  return fetchAPI<PeerMutationResponse>('/peers', {
    method: 'DELETE',
    body: JSON.stringify({ uri }),
  });
}

/**
 * Bootstrap node with public peers (magic button)
 */
export async function bootstrap(): Promise<BootstrapResponse> {
  return fetchAPI<BootstrapResponse>('/bootstrap', {
    method: 'POST',
  });
}

/**
 * Get current exit-node (IPv6 gateway) status
 */
export async function getExitNode(): Promise<ExitNodeStatus> {
  return fetchAPI<ExitNodeStatus>('/exit-node');
}

/**
 * Enable or disable exit node (IPv6 gateway)
 */
export async function setExitNode(enabled: boolean): Promise<ExitNodeResponse> {
  return fetchAPI<ExitNodeResponse>('/exit-node', {
    method: 'POST',
    body: JSON.stringify({ enabled }),
  });
}

// =============================================================================
// DEVICE BOOK ("My Devices")
// =============================================================================

/**
 * List known devices, annotated with live mesh reachability.
 */
export async function getDevices(check = true): Promise<DevicesResponse> {
  return fetchAPI<DevicesResponse>(`/devices${check ? '' : '?check=0'}`);
}

/**
 * Add a device to the local address book.
 */
export async function addDevice(
  name: string,
  address: string,
  notes = ''
): Promise<{ status: string; device: Device }> {
  return fetchAPI('/devices', {
    method: 'POST',
    body: JSON.stringify({ name, address, notes }),
  });
}

/**
 * Rename / re-note an existing device.
 */
export async function updateDevice(
  address: string,
  fields: { name?: string; notes?: string }
): Promise<{ status: string; device: Device }> {
  return fetchAPI('/devices', {
    method: 'PUT',
    body: JSON.stringify({ address, ...fields }),
  });
}

/**
 * Remove a device by address.
 */
export async function removeDevice(
  address: string
): Promise<{ status: string; removed: boolean }> {
  return fetchAPI('/devices', {
    method: 'DELETE',
    body: JSON.stringify({ address }),
  });
}

/**
 * Get /etc/hosts-style entries for local name resolution (MagicDNS-lite).
 */
export async function getHostsExport(): Promise<{ hosts: string }> {
  return fetchAPI<{ hosts: string }>('/devices/hosts');
}

// =============================================================================
// CLIENT-SIDE EXIT NODE
// =============================================================================

/**
 * Current client-side exit-node status (are we routing through a device?).
 */
export async function getClientExit(): Promise<ClientExitStatus> {
  return fetchAPI<ClientExitStatus>('/client-exit');
}

/**
 * Route this node's traffic through a remote exit node (or stop).
 */
export async function setClientExit(
  enabled: boolean,
  address?: string,
  prefix = '::/0'
): Promise<ClientExitStatus & { status: string }> {
  return fetchAPI('/client-exit', {
    method: 'POST',
    body: JSON.stringify(enabled ? { enabled, address, prefix } : { enabled }),
  });
}

// =============================================================================
// NETWORK MEMBERSHIP
// =============================================================================

export async function getNetwork(): Promise<NetworkStatus> {
  return fetchAPI<NetworkStatus>('/network');
}

export async function createNetwork(name: string): Promise<NetworkStatus> {
  return fetchAPI<NetworkStatus>('/network/create', {
    method: 'POST',
    body: JSON.stringify({ name }),
  });
}

export async function getNetworkInvite(): Promise<NetworkInvite> {
  return fetchAPI<NetworkInvite>('/network/invite');
}

export async function joinNetwork(
  network_id: string,
  owner_address: string,
  name: string
): Promise<NetworkStatus & { status: string; warning?: string }> {
  return fetchAPI('/network/join', {
    method: 'POST',
    body: JSON.stringify({ network_id, owner_address, name }),
  });
}

export async function approveDevice(node_key: string): Promise<NetworkStatus> {
  return fetchAPI('/network/approve', {
    method: 'POST',
    body: JSON.stringify({ node_key }),
  });
}

export async function denyDevice(node_key: string): Promise<NetworkStatus> {
  return fetchAPI('/network/deny', {
    method: 'POST',
    body: JSON.stringify({ node_key }),
  });
}

export async function revokeDevice(node_key: string): Promise<NetworkStatus> {
  return fetchAPI('/network/revoke', {
    method: 'POST',
    body: JSON.stringify({ node_key }),
  });
}

export async function syncNetwork(): Promise<NetworkStatus> {
  return fetchAPI('/network/sync', { method: 'POST' });
}

export async function setEnforcement(enabled: boolean): Promise<NetworkStatus> {
  return fetchAPI('/network/enforcement', {
    method: 'POST',
    body: JSON.stringify({ enabled }),
  });
}

export async function setPrivateMode(
  enabled: boolean
): Promise<{ status: string; enabled: boolean; note: string }> {
  return fetchAPI('/network/private-mode', {
    method: 'POST',
    body: JSON.stringify({ enabled }),
  });
}

export async function leaveNetwork(): Promise<{ role: string }> {
  return fetchAPI('/network/leave', { method: 'POST' });
}

// =============================================================================
// REMOTE-ADMIN DEVICES (pair a phone to manage this node over the mesh)
// =============================================================================

export interface AdminDevice {
  id: string;
  name: string;
  bound_address: string | null;
  claimed: boolean;
  created: string | null;
  last_seen: string | null;
  expires: string | null;
}

export interface AdminDeviceCreated {
  device: AdminDevice;
  token: string;
  base_url: string;
  pairing_qr: string | null; // Base64 data URI, or null if address unknown
  note: string;
}

/** List paired admin devices (loopback only; never returns tokens). */
export async function listAdminDevices(): Promise<{ devices: AdminDevice[] }> {
  return fetchAPI<{ devices: AdminDevice[] }>('/admin/devices');
}

/**
 * Authorize a new remote-admin device (loopback only). Returns the token once.
 * If `address` (the device's Yggdrasil address) is given the token is bound to
 * it immediately; otherwise it is claim-on-first-use.
 */
export async function addAdminDevice(
  name: string,
  address?: string
): Promise<AdminDeviceCreated> {
  return fetchAPI<AdminDeviceCreated>('/admin/devices', {
    method: 'POST',
    body: JSON.stringify(address ? { name, address } : { name }),
  });
}

/** Revoke a paired admin device (loopback only; immediate). */
export async function revokeAdminDevice(
  id: string
): Promise<{ status: string; id: string }> {
  return fetchAPI(`/admin/devices/${id}`, { method: 'DELETE' });
}

// =============================================================================
// HOOKS (for use in React components)
// =============================================================================

/**
 * Poll an API endpoint at a specified interval
 * Returns [data, error, isLoading]
 */
export function usePolling<T>(
  fetcher: () => Promise<T>,
  interval: number = 2000
): [T | null, Error | null, boolean] {
  const [data, setData] = React.useState<T | null>(null);
  const [error, setError] = React.useState<Error | null>(null);
  const [isLoading, setIsLoading] = React.useState(true);
  
  React.useEffect(() => {
    let cancelled = false;
    
    const poll = async () => {
      try {
        const result = await fetcher();
        if (!cancelled) {
          setData(result);
          setError(null);
          setIsLoading(false);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err : new Error('Unknown error'));
          setIsLoading(false);
        }
      }
    };
    
    // Initial fetch
    poll();
    
    // Set up polling
    const intervalId = setInterval(poll, interval);
    
    return () => {
      cancelled = true;
      clearInterval(intervalId);
    };
  }, [fetcher, interval]);
  
  return [data, error, isLoading];
}

// Export React for the hook
import React from 'react';
