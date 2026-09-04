/**
 * QR scanning for the instructor session screen.
 *
 * Native BarcodeDetector where available (Chrome/Android — likely most
 * instructor phones): zero bundle cost, hardware-accelerated. jsQR is loaded
 * lazily only where it is missing (iOS Safari, desktop Firefox), so Android
 * users never download it.
 *
 * getUserMedia requires a secure context. Over plain HTTP on a LAN address the
 * camera is refused outright, which is why every failure below maps to its own
 * message and the manual-code path always stays reachable.
 */

export type ScannerError = 'denied' | 'no_camera' | 'insecure_context' | 'unknown';

export function hasNativeBarcodeDetector(): boolean {
  return typeof (window as any).BarcodeDetector === 'function';
}

export function cameraErrorKind(err: { name?: string }): ScannerError {
  switch (err?.name) {
    case 'NotAllowedError':
    case 'SecurityError':
      return 'denied';
    case 'NotFoundError':
    case 'DevicesNotFoundError':
      return 'no_camera';
    case 'TypeError':
      // navigator.mediaDevices is undefined outside a secure context, so the
      // call throws a TypeError rather than a DOMException.
      return 'insecure_context';
    default:
      return 'unknown';
  }
}

export class QrScanner {
  private stream: MediaStream | null = null;
  private raf = 0;
  private stopped = false;

  async start(video: HTMLVideoElement, onCode: (code: string) => void): Promise<void> {
    this.stopped = false;
    if (!navigator.mediaDevices?.getUserMedia) {
      throw { name: 'TypeError' };
    }
    this.stream = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: 'environment' },
    });
    video.srcObject = this.stream;
    await video.play();

    if (hasNativeBarcodeDetector()) {
      const detector = new (window as any).BarcodeDetector({ formats: ['qr_code'] });
      const tick = async () => {
        if (this.stopped) return;
        try {
          const found = await detector.detect(video);
          if (found?.length) {
            onCode(found[0].rawValue);
            return;
          }
        } catch {
          // A transient decode failure between frames is normal.
        }
        this.raf = requestAnimationFrame(tick);
      };
      this.raf = requestAnimationFrame(tick);
      return;
    }

    const jsQR = (await import('jsqr')).default;
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d')!;
    const tick = () => {
      if (this.stopped) return;
      if (video.readyState === video.HAVE_ENOUGH_DATA) {
        canvas.width = video.videoWidth;
        canvas.height = video.videoHeight;
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
        const image = ctx.getImageData(0, 0, canvas.width, canvas.height);
        const result = jsQR(image.data, image.width, image.height);
        if (result?.data) {
          onCode(result.data);
          return;
        }
      }
      this.raf = requestAnimationFrame(tick);
    };
    this.raf = requestAnimationFrame(tick);
  }

  /**
   * Must be called on destroy and on leaving the scanning state, or the camera
   * indicator stays lit and the battery drains.
   */
  stop(): void {
    this.stopped = true;
    if (this.raf) cancelAnimationFrame(this.raf);
    this.raf = 0;
    this.stream?.getTracks().forEach(t => t.stop());
    this.stream = null;
  }
}
