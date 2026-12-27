import { Service as MediaService } from '../../../bindings/typhon/internal/media';
import { errorCode } from '../i18n';
import { desktopCall } from './bridge';

const UNAVAILABLE = 'media.unavailable';

export function isMediaUnavailable(err: unknown): boolean {
  return errorCode(err) === UNAVAILABLE;
}

export interface MediaTrack {
  app: string;
  title: string;
  artist: string;
  album: string;
  playing: boolean;
  canPlayPause: boolean;
  canNext: boolean;
  canPrev: boolean;
}

export interface MediaState {
  supported: boolean;
  active: boolean;
  track: MediaTrack;
}

const emptyTrack: MediaTrack = {
  app: '',
  title: '',
  artist: '',
  album: '',
  playing: false,
  canPlayPause: false,
  canNext: false,
  canPrev: false,
};

export function toMediaState(value: unknown): MediaState {
  const state = value as Partial<MediaState> | null;
  const track = (state?.track ?? {}) as Partial<MediaTrack>;
  return {
    supported: state?.supported === true,
    active: state?.active === true,
    track: {
      app: track.app ?? '',
      title: track.title ?? '',
      artist: track.artist ?? '',
      album: track.album ?? '',
      playing: track.playing === true,
      canPlayPause: track.canPlayPause === true,
      canNext: track.canNext === true,
      canPrev: track.canPrev === true,
    },
  };
}

export function currentMedia(): Promise<MediaState> {
  return desktopCall(
    async () => toMediaState(await MediaService.Current()),
    async () => ({ supported: false, active: false, track: emptyTrack }),
  );
}

export async function mediaToggle(): Promise<void> {
  await MediaService.TogglePlayPause();
}

export async function mediaNext(): Promise<void> {
  await MediaService.Next();
}

export async function mediaPrevious(): Promise<void> {
  await MediaService.Previous();
}
