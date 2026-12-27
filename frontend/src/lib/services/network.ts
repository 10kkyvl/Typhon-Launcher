import { Manager } from '../../../bindings/typhon/internal/download';
import { desktopCall, requireDesktop } from './bridge';

export type NetworkMode = 'direct' | 'interface' | 'proxy';

export interface NetworkState {
  mode: string;
  state: string;
  code: string;
  reason: string;
  address: string;
  warning: string;
}

export interface NetInterface {
  name: string;
  description: string;
  addresses: string[];
  up: boolean;
  vpnLike: boolean;
}

export function getNetworkStatus(): Promise<NetworkState> {
  return desktopCall(
    async () => (await Manager.NetworkStatus()) as NetworkState,
    async () => ({ mode: 'direct', state: 'ok', code: '', reason: '', address: '', warning: '' }),
  );
}

export function listNetworkInterfaces(): Promise<NetInterface[]> {
  return desktopCall(
    async () => {
      const list = await Manager.ListNetworkInterfaces();
      return (list ?? []).map((item) => ({ ...item, addresses: item.addresses ?? [] }));
    },
    async () => [],
  );
}

export function hasProxyPassword(): Promise<boolean> {
  return desktopCall(async () => await Manager.HasProxyPassword(), async () => false);
}

export async function setProxyPassword(username: string, password: string): Promise<void> {
  requireDesktop();
  await Manager.SetProxyPassword(username, password);
}

export async function testProxy(): Promise<void> {
  requireDesktop();
  await Manager.TestProxy();
}
