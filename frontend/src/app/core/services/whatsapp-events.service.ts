import { Injectable, NgZone } from '@angular/core';
import { Observable } from 'rxjs';
import { environment } from '../../../environments/environment';
import { WhatsAppEvent } from '../models/whatsapp.model';

/**
 * Live WhatsApp dashboard updates over server-sent events: session status and
 * message-log rows share one connection, discriminated by the SSE event name.
 *
 * This deliberately does NOT use EventSource: the stream sits behind the same
 * manager-only JWT guard as the rest of /api/admin/*, EventSource cannot set an
 * Authorization header, and passing the token in the query string would write it
 * into every access log. fetch() can send the header, so we read the body stream
 * and parse the SSE frames ourselves.
 */
@Injectable({ providedIn: 'root' })
export class WhatsAppEventsService {
  constructor(private zone: NgZone) {}

  stream$(): Observable<WhatsAppEvent> {
    return new Observable<WhatsAppEvent>(subscriber => {
      const ctrl = new AbortController();
      const token = localStorage.getItem('token');

      (async () => {
        try {
          const res = await fetch(`${environment.apiBaseUrl}/api/admin/whatsapp/events`, {
            headers: token ? { Authorization: `Bearer ${token}` } : {},
            signal: ctrl.signal,
          });
          if (!res.ok || !res.body) {
            throw new Error(`stream failed: ${res.status}`);
          }

          const reader = res.body.getReader();
          const decoder = new TextDecoder();
          const NL = String.fromCharCode(10);
          let buffer = '';

          for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            buffer += decoder.decode(value, { stream: true });

            // Frames are separated by a blank line. Keep the trailing partial.
            const frames = buffer.split(NL + NL);
            buffer = frames.pop() ?? '';

            for (const frame of frames) {
              const lines = frame.split(NL);
              const name = lines
                .filter(l => l.startsWith('event:'))
                .map(l => l.slice(6).trim())[0];
              const data = lines
                .filter(l => l.startsWith('data:'))
                .map(l => l.slice(5).trim())
                .join('');
              if (!data || (name !== 'status' && name !== 'message')) {
                continue; // keep-alive comment, or an event type we do not handle
              }
              try {
                const parsed = JSON.parse(data);
                // Run inside the zone so the template updates on arrival.
                this.zone.run(() =>
                  subscriber.next({ type: name, data: parsed } as WhatsAppEvent));
              } catch {
                /* ignore a malformed frame rather than killing the stream */
              }
            }
          }
          this.zone.run(() => subscriber.complete());
        } catch (err) {
          if (!ctrl.signal.aborted) {
            this.zone.run(() => subscriber.error(err));
          }
        }
      })();

      return () => ctrl.abort();
    });
  }
}
