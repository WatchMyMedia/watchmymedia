import {Display} from '@amazon-devices/kepler-graphics';
import {KeplerIdentifiers} from '@amazon-devices/kepler-identifiers';
import {
  CodecMimeType,
  KeplerMediaDescriptor,
  MediaFormat,
  VideoDecoderConfig,
} from '@amazon-devices/keplermediadescriptor';
import {osVersion, type Facts} from './bridge';

/** How long the page waits for what the TV is. It starts without what hasn't come by then. */
const WAIT_MS = 1500;

/** An answer from the system, or `otherwise` when it fails or takes too long. */
async function asked<T>(ask: () => T | Promise<T>, otherwise: T): Promise<T> {
  const late = new Promise<T>(resolve => {
    setTimeout(() => resolve(otherwise), WAIT_MS);
  });
  try {
    return await Promise.race([(async () => ask())(), late]);
  } catch {
    return otherwise;
  }
}

async function decoders(type: CodecMimeType): Promise<number> {
  const config = new VideoDecoderConfig();
  config.mediaFormat = new MediaFormat(type);
  return (await KeplerMediaDescriptor.queryMediaCapabilities(config)).length;
}

/**
 * Whether Vega has an HEVC decoder. Amazon's release notes for Vega OS 2.0
 * say that on the Fire TV Stick HD (2026) HEVC streams load forever without
 * an error, and that the system lists no decoder for it. No answer at all
 * (the Virtual Device lists nothing, H.264 included) rules nothing out:
 * the page still asks the WebView.
 */
async function hevc(): Promise<boolean> {
  const [h264, h265] = await Promise.all([decoders(CodecMimeType.MIME_AVC), decoders(CodecMimeType.MIME_HEVC)]);
  return h264 === 0 || h265 > 0;
}

/** What this Fire TV is, for the page: read once, before the WebView is made. */
export async function readFacts(): Promise<Facts> {
  const [model, agent, hdr, playsHevc] = await Promise.all([
    // Without the privilege for the name its owner gave the TV, which the app doesn't ask for, this is the model.
    asked<string | undefined>(() => KeplerIdentifiers.getFriendlyDeviceName(), undefined),
    asked<string | undefined>(() => KeplerIdentifiers.getUserAgent(), undefined),
    asked(() => Display.isHDRSupported(), false),
    asked(hevc, true),
  ]);
  const os = osVersion(agent);
  return {...(model ? {model} : {}), ...(os ? {os} : {}), hdr, hevc: playsHevc};
}
