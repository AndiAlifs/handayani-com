import { TestBed } from '@angular/core/testing';
import { NgZone } from '@angular/core';
import { Observable, Subscription, config } from 'rxjs';
import { WhatsAppEventsService } from './whatsapp-events.service';
import { WhatsAppEvent } from '../models/whatsapp.model';
import { environment } from '../../../environments/environment';

const EVENTS_URL = `${environment.apiBaseUrl}/api/admin/whatsapp/events`;
const enc = new TextEncoder();

/** Lets the async reader loop run: a few macrotasks drain every pending read. */
const settle = () => new Promise<void>(r => setTimeout(r, 0));

interface Outcome {
  events: WhatsAppEvent[];
  error: unknown;
  completed: boolean;
}

/** Subscribes and resolves once the stream completes or errors. */
function collect(obs: Observable<WhatsAppEvent>): { done: Promise<Outcome>; out: Outcome; sub: Subscription } {
  const out: Outcome = { events: [], error: undefined, completed: false };
  let sub!: Subscription;
  const done = new Promise<Outcome>(resolve => {
    sub = obs.subscribe({
      next: ev => out.events.push(ev),
      error: err => { out.error = err; resolve(out); },
      complete: () => { out.completed = true; resolve(out); },
    });
  });
  return { done, out, sub };
}

/**
 * A fetch stand-in whose response body is a ReadableStream the test drives.
 * Like the real fetch, it fails the body read once the request is aborted.
 */
function stubStreamingFetch() {
  let controller!: ReadableStreamDefaultController<Uint8Array>;
  const body = new ReadableStream<Uint8Array>({ start(c) { controller = c; } });
  const state: { init?: RequestInit } = {};
  const spy = spyOn(window, 'fetch').and.callFake((_input: RequestInfo | URL, init?: RequestInit) => {
    state.init = init;
    init?.signal?.addEventListener('abort', () =>
      controller.error(new DOMException('The user aborted a request.', 'AbortError')));
    return Promise.resolve(new Response(body, { status: 200 }));
  });
  return {
    spy,
    state,
    push: (text: string) => controller.enqueue(enc.encode(text)),
    pushBytes: (bytes: Uint8Array) => controller.enqueue(bytes),
    close: () => controller.close(),
    fail: (err: unknown) => controller.error(err),
  };
}

describe('WhatsAppEventsService', () => {
  let service: WhatsAppEventsService;

  beforeEach(() => {
    TestBed.configureTestingModule({});
    service = TestBed.inject(WhatsAppEventsService);
    localStorage.clear();
  });

  afterEach(() => localStorage.clear());

  it('is lazy: nothing is fetched until someone subscribes', () => {
    const f = stubStreamingFetch();
    service.stream$();
    expect(f.spy).not.toHaveBeenCalled();
  });

  it('GETs the manager events endpoint with the bearer token from localStorage', async () => {
    localStorage.setItem('token', 'jwt-abc');
    const f = stubStreamingFetch();
    const { done } = collect(service.stream$());
    f.close();
    await done;

    expect(f.spy).toHaveBeenCalledTimes(1);
    expect(f.spy.calls.mostRecent().args[0]).toBe(EVENTS_URL);
    expect(f.state.init?.headers).toEqual({ Authorization: 'Bearer jwt-abc' });
    expect(f.state.init?.signal instanceof AbortSignal).toBeTrue();
  });

  it('sends no Authorization header at all when there is no token (never "Bearer null")', async () => {
    const f = stubStreamingFetch();
    const { done } = collect(service.stream$());
    f.close();
    await done;

    expect(f.state.init?.headers).toEqual({});
  });

  it('parses status and message frames, including frames split across chunks', async () => {
    const f = stubStreamingFetch();
    const { done } = collect(service.stream$());

    const status = { sessionName: 'default', status: 'WORKING', phoneNumber: '62811', pairedAt: null, lastSyncedAt: 'x' };
    const message = { id: 7, direction: 'outbound', phoneNumber: '62811', content: 'Halo', status: 'sent' };

    // One whole frame in one chunk.
    f.push(`event: status\ndata: ${JSON.stringify(status)}\n\n`);
    // A frame cut mid-JSON and mid-separator.
    const msgFrame = `event: message\ndata: ${JSON.stringify(message)}\n\n`;
    f.push(msgFrame.slice(0, 20));
    f.push(msgFrame.slice(20, msgFrame.length - 1));
    f.push(msgFrame.slice(msgFrame.length - 1));
    f.close();

    const out = await done;
    expect(out.error).toBeUndefined();
    expect(out.completed).toBeTrue();
    expect(out.events).toEqual([
      { type: 'status', data: status } as unknown as WhatsAppEvent,
      { type: 'message', data: message } as unknown as WhatsAppEvent,
    ]);
  });

  it('decodes a multi-byte character whose bytes straddle two chunks', async () => {
    const f = stubStreamingFetch();
    const { done } = collect(service.stream$());

    const bytes = enc.encode('event: message\ndata: {"id":1,"content":"café"}\n\n');
    // 'é' is two bytes in UTF-8; split between them.
    const cut = bytes.indexOf(0xc3) + 1;
    f.pushBytes(bytes.slice(0, cut));
    f.pushBytes(bytes.slice(cut));
    f.close();

    const out = await done;
    expect(out.events.length).toBe(1);
    expect((out.events[0].data as any).content).toBe('café');
  });

  it('joins multi-line data fields into one JSON payload', async () => {
    const f = stubStreamingFetch();
    const { done } = collect(service.stream$());
    f.push('event: message\ndata: {"id": 3,\ndata: "content": "x"}\n\n');
    f.close();

    const out = await done;
    expect(out.events).toEqual([{ type: 'message', data: { id: 3, content: 'x' } } as any]);
  });

  it('skips keep-alives, unnamed frames, unknown event names and malformed JSON without dying', async () => {
    const f = stubStreamingFetch();
    const { done } = collect(service.stream$());

    f.push(': keep-alive\n\n');                       // comment, no data
    f.push('event: status\n\n');                       // named, but empty data
    f.push('data: {"id":1}\n\n');                      // data without an event name
    f.push('event: typing\ndata: {"id":2}\n\n');       // an event type we do not handle
    f.push('event: message\ndata: {not json\n\n');     // malformed payload
    f.push('event: message\ndata: {"id":9}\n\n');      // the stream is still alive after all that
    f.push('event: status\ndata: {"status":"STOP');    // trailing partial frame, never terminated
    f.close();

    const out = await done;
    expect(out.error).toBeUndefined();
    expect(out.completed).toBeTrue();
    expect(out.events).toEqual([{ type: 'message', data: { id: 9 } } as any]);
  });

  it('emits and completes inside the Angular zone so the template updates on arrival', async () => {
    const f = stubStreamingFetch();
    const seen: boolean[] = [];
    // Subscribed from outside Angular's zone, as the fetch continuation would be.
    const done = new Promise<void>(resolve => {
      TestBed.inject(NgZone).runOutsideAngular(() => service.stream$().subscribe({
        next: () => seen.push(NgZone.isInAngularZone()),
        complete: () => { seen.push(NgZone.isInAngularZone()); resolve(); },
      }));
    });
    f.push('event: message\ndata: {"id":1}\n\n');
    f.close();
    await done;

    expect(seen).toEqual([true, true]);
  });

  it('reports errors inside the Angular zone too', async () => {
    spyOn(window, 'fetch').and.resolveTo(new Response('x', { status: 500 }));
    const inZone = await new Promise<boolean>(resolve => {
      TestBed.inject(NgZone).runOutsideAngular(() => service.stream$().subscribe({
        error: () => resolve(NgZone.isInAngularZone()),
      }));
    });
    expect(inZone).toBeTrue();
  });

  it('errors with the HTTP status when the response is not ok', async () => {
    spyOn(window, 'fetch').and.resolveTo(new Response('forbidden', { status: 403 }));
    const out = await collect(service.stream$()).done;

    expect(out.completed).toBeFalse();
    expect(out.events).toEqual([]);
    expect(out.error instanceof Error).toBeTrue();
    expect((out.error as Error).message).toBe('stream failed: 403');
  });

  it('errors when an ok response carries no body to read', async () => {
    spyOn(window, 'fetch').and.resolveTo(new Response(null, { status: 200 }));
    const out = await collect(service.stream$()).done;

    expect((out.error as Error).message).toBe('stream failed: 200');
  });

  it('propagates a network failure from fetch itself', async () => {
    const boom = new TypeError('Failed to fetch');
    spyOn(window, 'fetch').and.rejectWith(boom);
    const out = await collect(service.stream$()).done;

    expect(out.error).toBe(boom);
  });

  it('propagates a failure in the middle of the body, after earlier events were delivered', async () => {
    const f = stubStreamingFetch();
    const { done } = collect(service.stream$());
    f.push('event: message\ndata: {"id":1}\n\n');
    await settle();
    const broken = new Error('connection reset');
    f.fail(broken);

    const out = await done;
    expect(out.events.length).toBe(1);
    expect(out.completed).toBeFalse();
    expect(out.error).toBe(broken);
  });

  describe('unsubscribing', () => {
    // After unsubscribe, RxJS drops any error()/complete() the producer still
    // calls and reports it here instead, so this sees a late error even though
    // the observer cannot.
    let stopped: unknown[];
    let previous: typeof config.onStoppedNotification;
    beforeEach(() => {
      stopped = [];
      previous = config.onStoppedNotification;
      config.onStoppedNotification = n => { stopped.push(n); };
    });
    afterEach(() => { config.onStoppedNotification = previous; });

    const drain = async () => { await settle(); await settle(); await settle(); };

    it('aborts the request mid-stream and does not surface the abort as an error', async () => {
      const f = stubStreamingFetch();
      const { out, sub } = collect(service.stream$());

      f.push('event: message\ndata: {"id":1}\n\n');
      await settle();
      expect(out.events.length).toBe(1);

      sub.unsubscribe();
      await drain();

      expect(f.state.init?.signal?.aborted).toBeTrue();
      // The aborted read rejected, but the service swallowed it: no error (and
      // no completion) was even attempted on the closed subscriber.
      expect(stopped).toEqual([]);
      expect(out.error).toBeUndefined();
      expect(out.completed).toBeFalse();
    });

    it('aborts quietly when unsubscribed before fetch resolves', async () => {
      let seenSignal: AbortSignal | undefined;
      spyOn(window, 'fetch').and.callFake((_i: RequestInfo | URL, init?: RequestInit) => {
        seenSignal = init?.signal ?? undefined;
        return new Promise<Response>((_res, rej) =>
          init?.signal?.addEventListener('abort', () => rej(new DOMException('aborted', 'AbortError'))));
      });
      const { out, sub } = collect(service.stream$());
      sub.unsubscribe();
      await drain();

      expect(seenSignal?.aborted).toBeTrue();
      expect(stopped).toEqual([]);
      expect(out.error).toBeUndefined();
    });

    it('the hook really does catch a late error (guards the two tests above)', async () => {
      const late = new Observable<number>(s => { setTimeout(() => s.error(new Error('late'))); });
      late.subscribe({ error: () => {} }).unsubscribe();
      await drain();
      expect(stopped.length).toBe(1);
    });
  });
});
