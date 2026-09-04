import { hasNativeBarcodeDetector, cameraErrorKind, QrScanner } from './qr-scanner';

describe('qr-scanner', () => {
  it('detects the native BarcodeDetector when present', () => {
    (window as any).BarcodeDetector = class {};
    expect(hasNativeBarcodeDetector()).toBeTrue();
    delete (window as any).BarcodeDetector;
    expect(hasNativeBarcodeDetector()).toBeFalse();
  });

  // Each failure needs its own message: "permission denied" and "the page
  // isn't HTTPS" require completely different actions from the instructor.
  it('classifies camera failures distinctly', () => {
    expect(cameraErrorKind({ name: 'NotAllowedError' })).toBe('denied');
    expect(cameraErrorKind({ name: 'SecurityError' })).toBe('denied');
    expect(cameraErrorKind({ name: 'NotFoundError' })).toBe('no_camera');
    expect(cameraErrorKind({ name: 'TypeError' })).toBe('insecure_context');
    expect(cameraErrorKind({ name: 'Whatever' })).toBe('unknown');
  });

  // stop() must be safe before start(): the component calls it on destroy
  // whether or not scanning ever began.
  it('stop() is safe when never started', () => {
    const s = new QrScanner();
    expect(() => s.stop()).not.toThrow();
  });
});
