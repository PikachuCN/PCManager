import { getToken } from '@/services/api';

/**
 * 将单声道 16-bit PCM 封装为浏览器可直接播放的标准 WAV 音频
 */
export function pcmToWav(pcm: Uint8Array, sampleRate = 24000): ArrayBuffer {
  const dataSize = pcm.byteLength;
  const buf = new ArrayBuffer(44 + dataSize);
  const dv = new DataView(buf);
  const writeStr = (offset: number, s: string) => {
    for (let i = 0; i < s.length; i++) {
      dv.setUint8(offset + i, s.charCodeAt(i));
    }
  };
  writeStr(0, 'RIFF');
  dv.setUint32(4, 36 + dataSize, true);
  writeStr(8, 'WAVE');
  writeStr(12, 'fmt ');
  dv.setUint32(16, 16, true);
  dv.setUint16(20, 1, true); // PCM
  dv.setUint16(22, 1, true); // Mono
  dv.setUint32(24, sampleRate, true);
  dv.setUint32(28, sampleRate * 2, true);
  dv.setUint16(32, 2, true);
  dv.setUint16(34, 16, true);
  writeStr(36, 'data');
  dv.setUint32(40, dataSize, true);
  new Uint8Array(buf, 44).set(pcm);
  return buf;
}

function isSilkHeader(bytes: Uint8Array): boolean {
  if (bytes.length < 10) return false;
  // 微信 SILK 通常以 0x02 + "#!SILK_V3" 或 "#!SILK_V3" 开头
  const head = String.fromCharCode(...Array.from(bytes.slice(0, 12)));
  return head.includes('#!SILK_V3');
}

export interface PlayVoiceResult {
  audio?: HTMLAudioElement;
  fallbackDownload?: boolean;
  reason?: string;
}

/**
 * 播放微信语音（自动识别 WAV/MP3/OGG 浏览器原生格式；SILK 格式尝试全局解码器或优雅降级提示下载）
 */
export async function playWechatVoice(
  url: string,
  onEnded?: () => void,
): Promise<PlayVoiceResult> {
  const headers: Record<string, string> = {};
  const token = getToken();
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }

  const resp = await fetch(url, { headers });
  if (!resp.ok) {
    throw new Error(`语音文件拉取失败 (HTTP ${resp.status})`);
  }

  const contentType = resp.headers.get('content-type') || '';
  const ab = await resp.arrayBuffer();
  const bytes = new Uint8Array(ab);

  // 非 SILK 格式（如服务端已转码 WAV / MP3 / OGG），直接使用原生 Audio 播放
  if (!isSilkHeader(bytes) || contentType.includes('wav') || contentType.includes('mpeg')) {
    const blob = new Blob([ab], { type: contentType || 'audio/wav' });
    const objUrl = URL.createObjectURL(blob);
    const audio = new Audio(objUrl);
    const cleanup = () => {
      URL.revokeObjectURL(objUrl);
      onEnded?.();
    };
    audio.onended = cleanup;
    audio.onerror = cleanup;
    await audio.play();
    return { audio };
  }

  // 尝试调用挂载在 window 上的可选 SILK WASM 解码器（如 window.__PCMANAGER_SILK_DECODE__）
  const globalDecoder = (window as any).__PCMANAGER_SILK_DECODE__ as
    | ((buf: Uint8Array, sampleRate: number) => Promise<{ data: Uint8Array } | Uint8Array>)
    | undefined;

  if (typeof globalDecoder === 'function') {
    const decoded = await globalDecoder(bytes, 24000);
    const pcm = decoded instanceof Uint8Array ? decoded : new Uint8Array(decoded.data);
    const wav = pcmToWav(pcm, 24000);
    const objUrl = URL.createObjectURL(new Blob([wav], { type: 'audio/wav' }));
    const audio = new Audio(objUrl);
    const cleanup = () => {
      URL.revokeObjectURL(objUrl);
      onEnded?.();
    };
    audio.onended = cleanup;
    audio.onerror = cleanup;
    await audio.play();
    return { audio };
  }

  // 优雅降级：返回标记由调用方提示并触发下载原始 .silk 文件
  onEnded?.();
  return {
    fallbackDownload: true,
    reason: '当前音频为微信原生 SILK_V3 编码，浏览器原生音频引擎不支持直接解码，可点击下载本地播放',
  };
}
