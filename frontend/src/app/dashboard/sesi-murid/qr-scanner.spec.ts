import { hasNativeBarcodeDetector, cameraErrorKind, QrScanner } from './qr-scanner';

/**
 * Version-1 QR code (21x21 modules, no quiet zone) encoding "ABC123",
 * generated with github.com/skip2/go-qrcode — the same library the gateway
 * uses to render a student's QR. Drawn onto a canvas below so the jsQR
 * fallback decodes a real code end to end.
 */
const QR_ABC123 = [
  '111111100101101111111',
  '100000100111001000001',
  '101110101101101011101',
  '101110100101001011101',
  '101110100010101011101',
  '100000100000101000001',
  '111111101010101111111',
  '000000001101100000000',
  '111011111111011000100',
  '111000000110001000000',
  '010101100100100010110',
  '101001011110001001010',
  '010110110010101011010',
  '000000001101010101100',
  '111111101001011100001',
  '100000101001110111001',
  '101110101011011101101',
  '101110100100001100010',
  '101110101010100011001',
  '100000101010001100011',
  '111111101100101010101',
];

describe('qr-scanner', () => {
  it('detects the native BarcodeDetector when present', () => {
    const original = Object.getOwnPropertyDescriptor(window, 'BarcodeDetector');
    (window as any).BarcodeDetector = class {};
    expect(hasNativeBarcodeDetector()).toBeTrue();
    delete (window as any).BarcodeDetector;
    expect(hasNativeBarcodeDetector()).toBeFalse();
    if (original) Object.defineProperty(window, 'BarcodeDetector', original);
  });

  // Each failure needs its own message: "permission denied" and "the page
  // isn't HTTPS" require completely different actions from the instructor.
  it('classifies camera failures distinctly', () => {
    expect(cameraErrorKind({ name: 'NotAllowedError' })).toBe('denied');
    expect(cameraErrorKind({ name: 'SecurityError' })).toBe('denied');
    expect(cameraErrorKind({ name: 'NotFoundError' })).toBe('no_camera');
    expect(cameraErrorKind({ name: 'DevicesNotFoundError' })).toBe('no_camera');
    expect(cameraErrorKind({ name: 'TypeError' })).toBe('insecure_context');
    expect(cameraErrorKind({ name: 'Whatever' })).toBe('unknown');
  });

  it('classifies a missing or nameless error as unknown', () => {
    expect(cameraErrorKind({})).toBe('unknown');
    expect(cameraErrorKind(null as any)).toBe('unknown');
    expect(cameraErrorKind(undefined as any)).toBe('unknown');
  });

  // stop() must be safe before start(): the component calls it on destroy
  // whether or not scanning ever began.
  it('stop() is safe when never started', () => {
    const s = new QrScanner();
    expect(() => s.stop()).not.toThrow();
  });

  describe('start()', () => {
    let frames: FrameRequestCallback[];
    let nextRafId: number;
    let rafSpy: jasmine.Spy;
    let cancelSpy: jasmine.Spy;
    let track: { stop: jasmine.Spy };
    let stream: any;
    let gum: jasmine.Spy;
    let originalDetector: PropertyDescriptor | undefined;

    /** Runs the oldest queued animation frame and waits for it to settle. */
    async function runFrame(): Promise<void> {
      const cb = frames.shift();
      if (!cb) throw new Error('no frame queued');
      await (cb(0) as unknown as Promise<void> | undefined);
    }

    beforeEach(() => {
      frames = [];
      nextRafId = 1;
      rafSpy = spyOn(window, 'requestAnimationFrame').and.callFake((cb: FrameRequestCallback) => {
        frames.push(cb);
        return nextRafId++;
      });
      cancelSpy = spyOn(window, 'cancelAnimationFrame');
      track = { stop: jasmine.createSpy('track.stop') };
      stream = { getTracks: () => [track] };
      gum = spyOn(navigator.mediaDevices, 'getUserMedia').and.resolveTo(stream);
      originalDetector = Object.getOwnPropertyDescriptor(window, 'BarcodeDetector');
    });

    afterEach(() => {
      delete (window as any).BarcodeDetector;
      if (originalDetector) Object.defineProperty(window, 'BarcodeDetector', originalDetector);
    });

    // Outside a secure context navigator.mediaDevices does not exist at all.
    it('throws an insecure-context TypeError when mediaDevices is missing', async () => {
      spyOnProperty(navigator, 'mediaDevices', 'get').and.returnValue(undefined as any);
      const s = new QrScanner();
      await expectAsync(s.start({} as any, () => {})).toBeRejectedWith({ name: 'TypeError' });
      expect(cameraErrorKind({ name: 'TypeError' })).toBe('insecure_context');
    });

    it('throws the same TypeError when getUserMedia itself is missing', async () => {
      spyOnProperty(navigator, 'mediaDevices', 'get').and.returnValue({} as any);
      const s = new QrScanner();
      await expectAsync(s.start({} as any, () => {})).toBeRejectedWith({ name: 'TypeError' });
    });

    it('propagates a refused camera so the caller can classify it', async () => {
      const denied = { name: 'NotAllowedError' };
      gum.and.rejectWith(denied);
      const video = { play: jasmine.createSpy('play').and.resolveTo() } as any;
      const s = new QrScanner();
      await expectAsync(s.start(video, () => {})).toBeRejectedWith(denied);
      expect(video.play).not.toHaveBeenCalled();
      expect(rafSpy).not.toHaveBeenCalled();
    });

    it('propagates a missing camera', async () => {
      gum.and.rejectWith({ name: 'NotFoundError' });
      const s = new QrScanner();
      let caught: any;
      await s.start({ play: () => Promise.resolve() } as any, () => {}).catch(e => (caught = e));
      expect(cameraErrorKind(caught)).toBe('no_camera');
    });

    describe('with the native BarcodeDetector', () => {
      let detect: jasmine.Spy;
      let ctorArgs: any[];
      let video: any;

      beforeEach(() => {
        detect = jasmine.createSpy('detect');
        ctorArgs = [];
        (window as any).BarcodeDetector = function (this: any, opts: any) {
          ctorArgs.push(opts);
          this.detect = detect;
        };
        video = { play: jasmine.createSpy('play').and.resolveTo(), srcObject: null };
      });

      it('asks for the rear camera, attaches the stream and polls for a QR code', async () => {
        const onCode = jasmine.createSpy('onCode');
        const s = new QrScanner();
        await s.start(video, onCode);

        expect(gum).toHaveBeenCalledWith({ video: { facingMode: 'environment' } });
        expect(video.srcObject).toBe(stream);
        expect(video.play).toHaveBeenCalled();
        expect(ctorArgs).toEqual([{ formats: ['qr_code'] }]);
        expect(frames.length).toBe(1);

        // Nothing in frame yet: keep polling.
        detect.and.resolveTo([]);
        await runFrame();
        expect(detect).toHaveBeenCalledWith(video);
        expect(onCode).not.toHaveBeenCalled();
        expect(frames.length).toBe(1);

        // A null result is treated as nothing found.
        detect.and.resolveTo(null);
        await runFrame();
        expect(onCode).not.toHaveBeenCalled();
        expect(frames.length).toBe(1);

        // A transient decode failure between frames must not end the loop.
        detect.and.rejectWith(new Error('decode glitch'));
        await runFrame();
        expect(onCode).not.toHaveBeenCalled();
        expect(frames.length).toBe(1);

        // Found: the first code wins and polling stops.
        detect.and.resolveTo([{ rawValue: 'ABC123' }, { rawValue: 'OTHER' }]);
        await runFrame();
        expect(onCode).toHaveBeenCalledOnceWith('ABC123');
        expect(frames.length).toBe(0);
      });

      it('stop() cancels the pending frame, releases the camera and ends the loop', async () => {
        const onCode = jasmine.createSpy('onCode');
        const s = new QrScanner();
        await s.start(video, onCode);
        const queuedId = rafSpy.calls.mostRecent().returnValue;

        s.stop();
        expect(cancelSpy).toHaveBeenCalledWith(queuedId);
        expect(track.stop).toHaveBeenCalledTimes(1);

        // A frame that was already queued does nothing once stopped.
        detect.and.resolveTo([{ rawValue: 'LATE' }]);
        await runFrame();
        expect(detect).not.toHaveBeenCalled();
        expect(onCode).not.toHaveBeenCalled();
        expect(frames.length).toBe(0);

        // A second stop() has no stream or frame left to release.
        cancelSpy.calls.reset();
        s.stop();
        expect(cancelSpy).not.toHaveBeenCalled();
        expect(track.stop).toHaveBeenCalledTimes(1);
      });

      // The camera prompt can sit open for as long as the instructor takes to
      // answer it. Leaving the screen (or pressing Batal) meanwhile calls
      // stop() before there is a stream to stop; the stream that arrives
      // afterwards used to stay live, camera light on, on a screen that had
      // moved on.
      it('stop() while the camera is still starting releases it when it arrives', async () => {
        let grant!: (s: any) => void;
        gum.and.returnValue(new Promise(r => (grant = r)));
        const s = new QrScanner();
        const starting = s.start(video, () => {});

        s.stop();
        grant(stream);
        await starting;

        expect(track.stop).toHaveBeenCalledTimes(1);
        expect(video.play).not.toHaveBeenCalled();
        expect(frames.length).toBe(0);
      });

      it('a start overtaken by stop() and a new start leaves the new camera alone', async () => {
        let grantFirst!: (s: any) => void;
        const oldTrack = { stop: jasmine.createSpy('old.stop') };
        gum.and.returnValues(new Promise(r => (grantFirst = r)), Promise.resolve(stream));
        const onCode = jasmine.createSpy('onCode');
        const s = new QrScanner();

        const first = s.start(video, onCode);
        s.stop();
        await s.start(video, onCode);
        grantFirst({ getTracks: () => [oldTrack] });
        await first;

        expect(oldTrack.stop).toHaveBeenCalledTimes(1);
        expect(track.stop).not.toHaveBeenCalled();
        expect(video.srcObject).toBe(stream);
        detect.and.resolveTo([{ rawValue: 'NEW' }]);
        await runFrame();
        expect(onCode).toHaveBeenCalledOnceWith('NEW');
      });

      it('restarting after stop() scans again', async () => {
        const onCode = jasmine.createSpy('onCode');
        const s = new QrScanner();
        await s.start(video, onCode);
        s.stop();
        frames = [];

        await s.start(video, onCode);
        detect.and.resolveTo([{ rawValue: 'AGAIN' }]);
        await runFrame();
        expect(onCode).toHaveBeenCalledOnceWith('AGAIN');
      });
    });

    describe('with the jsQR fallback', () => {
      let source: any;

      /** A canvas posing as the <video>: drawImage accepts it, so jsQR decodes
       *  real pixels without a camera. */
      function makeSource(): any {
        const scale = 4;
        const quiet = 4;
        const size = (QR_ABC123.length + quiet * 2) * scale;
        const c: any = document.createElement('canvas');
        c.width = size;
        c.height = size;
        c.videoWidth = size;
        c.videoHeight = size;
        c.HAVE_ENOUGH_DATA = 4;
        c.readyState = 0;
        c.play = jasmine.createSpy('play').and.resolveTo();
        const ctx = c.getContext('2d');
        ctx.fillStyle = '#fff';
        ctx.fillRect(0, 0, size, size);
        return c;
      }

      function drawQr(c: any): void {
        const scale = 4;
        const quiet = 4;
        const ctx = c.getContext('2d');
        ctx.fillStyle = '#000';
        QR_ABC123.forEach((row, y) => {
          [...row].forEach((bit, x) => {
            if (bit === '1') ctx.fillRect((x + quiet) * scale, (y + quiet) * scale, scale, scale);
          });
        });
      }

      beforeEach(() => {
        delete (window as any).BarcodeDetector;
        source = makeSource();
      });

      it('waits for enough video data, ignores a blank frame, then decodes the code', async () => {
        const onCode = jasmine.createSpy('onCode');
        const s = new QrScanner();
        await s.start(source, onCode);

        expect(source.srcObject).toBe(stream);
        expect(source.play).toHaveBeenCalled();
        expect(frames.length).toBe(1);

        // Not enough data yet: no decode, just poll again.
        await runFrame();
        expect(onCode).not.toHaveBeenCalled();
        expect(frames.length).toBe(1);

        // Data ready but no QR in view.
        source.readyState = 4;
        await runFrame();
        expect(onCode).not.toHaveBeenCalled();
        expect(frames.length).toBe(1);

        // A real QR in view decodes and polling stops.
        drawQr(source);
        await runFrame();
        expect(onCode).toHaveBeenCalledOnceWith('ABC123');
        expect(frames.length).toBe(0);
      });

      it('does nothing on a queued frame after stop()', async () => {
        const onCode = jasmine.createSpy('onCode');
        const s = new QrScanner();
        await s.start(source, onCode);
        source.readyState = 4;
        drawQr(source);

        s.stop();
        expect(track.stop).toHaveBeenCalled();
        await runFrame();
        expect(onCode).not.toHaveBeenCalled();
        expect(frames.length).toBe(0);
      });
    });
  });
});
