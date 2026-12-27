import { Events } from '@wailsio/runtime';
import * as AppEvents from '../../bindings/events';

export { AppEvents };

// Wails also accepts arbitrary names for system events. Keep application
// listeners on the generated names and their matching payload types.
export type AppEventName = (typeof AppEvents)[keyof typeof AppEvents];
export type AppEventHandler<K extends AppEventName> = Events.WailsEventCallback<K>;

export function on<K extends AppEventName>(name: K, handler: AppEventHandler<K>) {
  return Events.On(name, handler);
}
