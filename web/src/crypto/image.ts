import { MAX_IMAGE_BYTES } from './cipher';

export const MAX_RAW_INPUT_BYTES = 20 * 1024 * 1024; // 20 MiB raw camera photo limit before client compression

export interface PreparedImage {
  bytes: Uint8Array;
  mime: 'image/webp' | 'image/jpeg';
  width: number;
  height: number;
}

/**
 * Strips EXIF (APP1), ICC (APP2), IPTC/Photoshop (APP13), and comment (COM)
 * metadata segments from a JPEG byte stream while preserving image scan data.
 */
export function stripJpegMetadataSegments(input: Uint8Array): Uint8Array {
  if (input.byteLength < 4 || input[0] !== 0xff || input[1] !== 0xd8) {
    return input;
  }
  const chunks: Uint8Array[] = [input.subarray(0, 2)]; // SOI
  let pos = 2;

  while (pos + 1 < input.byteLength) {
    if (input[pos] !== 0xff) {
      chunks.push(input.subarray(pos));
      break;
    }
    // Skip fill bytes 0xFF
    while (pos < input.byteLength && input[pos] === 0xff) {
      pos++;
    }
    if (pos >= input.byteLength) break;
    const marker = input[pos];
    pos++;

    // Start Of Scan (0xDA) or End Of Image (0xD9): copy remainder verbatim
    if (marker === 0xda || marker === 0xd9) {
      chunks.push(new Uint8Array([0xff, marker]));
      if (pos < input.byteLength) {
        chunks.push(input.subarray(pos));
      }
      break;
    }

    // Standalone markers without length (RST0-RST7, TEM)
    if ((marker >= 0xd0 && marker <= 0xd7) || marker === 0x01) {
      chunks.push(new Uint8Array([0xff, marker]));
      continue;
    }

    if (pos + 1 >= input.byteLength) break;
    const segLen = (input[pos] << 8) | input[pos + 1];
    if (segLen < 2 || pos + segLen > input.byteLength) {
      // Malformed segment; stop safely
      chunks.push(new Uint8Array([0xff, marker]));
      chunks.push(input.subarray(pos));
      break;
    }

    // Strip ALL non-JFIF application metadata segments (APP1-APP15: EXIF/XMP/ICC/IPTC/vendor)
    // and COM (0xFE) comments while preserving APP0 (0xE0 JFIF) and decoding markers.
    const isPrivacyMetadata =
      (marker >= 0xe1 && marker <= 0xef) ||
      marker === 0xfe;

    if (!isPrivacyMetadata) {
      chunks.push(new Uint8Array([0xff, marker]));
      chunks.push(input.subarray(pos, pos + segLen));
    }

    pos += segLen;
  }

  let total = 0;
  for (const c of chunks) total += c.byteLength;
  const out = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    out.set(c, offset);
    offset += c.byteLength;
  }
  return out;
}

/**
 * Decodes an image file onto an offscreen canvas to strip ALL EXIF / GPS / camera metadata,
 * then compresses to WebP/JPEG guaranteed <= 2 MiB before encryption.
 */
export async function prepareImageForBurn(file: File | Blob): Promise<PreparedImage> {
  if (!file.type || !file.type.startsWith('image/')) {
    throw new Error('仅支持图片文件（JPG / PNG / WebP / GIF）');
  }
  if (file.size === 0) {
    throw new Error('图片文件为空');
  }
  if (file.size > MAX_RAW_INPUT_BYTES) {
    throw new Error('原始图片过大（需小于 20 MB）');
  }

  const loaded = await loadDrawableImage(file);
  try {
    const dimensionSteps = [1920, 1440, 1080, 800];
    const qualitySteps = [0.86, 0.72, 0.58, 0.44];

    for (const maxDim of dimensionSteps) {
      const { width, height } = fitDimensions(loaded.width, loaded.height, maxDim);
      const canvas = document.createElement('canvas');
      canvas.width = width;
      canvas.height = height;
      try {
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          throw new Error('浏览器不支持 Canvas 图像处理');
        }
        ctx.clearRect(0, 0, width, height);
        ctx.drawImage(loaded.source, 0, 0, width, height);

        for (const q of qualitySteps) {
          const encoded = await encodeCanvas(canvas, loaded.source, width, height, q);
          if (encoded && encoded.bytes.byteLength <= MAX_IMAGE_BYTES) {
            const cleaned =
              encoded.mime === 'image/jpeg'
                ? stripJpegMetadataSegments(encoded.bytes)
                : encoded.bytes;
            return {
              bytes: cleaned,
              mime: encoded.mime,
              width,
              height,
            };
          }
        }
      } finally {
        canvas.width = 0;
        canvas.height = 0;
      }
    }
    throw new Error('图片压缩后仍超过 2 MB 上限，请选择更小的图片');
  } finally {
    loaded.release();
  }
}

interface DrawableImage {
  source: CanvasImageSource;
  width: number;
  height: number;
  release: () => void;
}

async function loadDrawableImage(blob: Blob): Promise<DrawableImage> {
  if (typeof createImageBitmap === 'function') {
    try {
      const bmp = await createImageBitmap(blob);
      return {
        source: bmp,
        width: bmp.width,
        height: bmp.height,
        release: () => bmp.close(),
      };
    } catch {
      // Fall back to HTMLImageElement if createImageBitmap rejects the format
    }
  }

  const url = URL.createObjectURL(blob);
  return new Promise<DrawableImage>((resolve, reject) => {
    const img = new Image();
    img.onload = () => {
      resolve({
        source: img,
        width: img.naturalWidth || img.width,
        height: img.naturalHeight || img.height,
        release: () => URL.revokeObjectURL(url),
      });
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error('无法解析该图片文件'));
    };
    img.src = url;
  });
}

function fitDimensions(w: number, h: number, maxDim: number): { width: number; height: number } {
  if (w <= maxDim && h <= maxDim) {
    return { width: Math.max(1, w), height: Math.max(1, h) };
  }
  const scale = maxDim / Math.max(w, h);
  return {
    width: Math.max(1, Math.round(w * scale)),
    height: Math.max(1, Math.round(h * scale)),
  };
}

async function encodeCanvas(
  canvas: HTMLCanvasElement,
  source: CanvasImageSource,
  width: number,
  height: number,
  quality: number
): Promise<{ bytes: Uint8Array; mime: 'image/webp' | 'image/jpeg' } | null> {
  const tryMime = (target: HTMLCanvasElement, mime: 'image/webp' | 'image/jpeg') =>
    new Promise<Blob | null>((resolve) => target.toBlob((b) => resolve(b), mime, quality));

  let blob = await tryMime(canvas, 'image/webp');
  let mime: 'image/webp' | 'image/jpeg' = 'image/webp';
  if (!blob || blob.type !== 'image/webp') {
    // JPEG has no alpha channel; composite onto an opaque dark backdrop before encoding.
    const jpegCanvas = document.createElement('canvas');
    jpegCanvas.width = width;
    jpegCanvas.height = height;
    try {
      const jctx = jpegCanvas.getContext('2d');
      if (jctx) {
        jctx.fillStyle = '#07080d';
        jctx.fillRect(0, 0, width, height);
        jctx.drawImage(source, 0, 0, width, height);
        blob = await tryMime(jpegCanvas, 'image/jpeg');
      } else {
        blob = await tryMime(canvas, 'image/jpeg');
      }
    } finally {
      jpegCanvas.width = 0;
      jpegCanvas.height = 0;
    }
    mime = 'image/jpeg';
  }
  if (!blob) return null;
  const buf = await blob.arrayBuffer();
  return { bytes: new Uint8Array(buf), mime };
}
