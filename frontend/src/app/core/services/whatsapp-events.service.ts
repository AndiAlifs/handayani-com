import { Injectable, NgZone } from '@angular/core';
import { Observable } from 'rxjs';
import { environment } from '../../../environments/environment';
import { WhatsAppStatus } from '../models/whatsapp.model';

/**
 * Live WAHA session status over server-sent events.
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

  status$(): Observable<WhatsAppStatus> {
    return new Observable<WhatsAppStatus>(subscriber => {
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
          let buffer = '';

          for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            buffer += decoder.decode(value, { stream: true });

            // Frames are separated by a blank line. Keep the trailing partial.
            const frames = buffer.split('\n\n');
            buffer = frames.pop() ?? '';

            for (const frame of frames) {
              const data = frame
                .split('\n')
                .filter(l => l.startsWith('data:'))
                .map(l => l.slice(5).trim())
                .join('');
              if (!data) continue; // keep-alive comment frame
              try {
                // Run inside the zone so the template updates on arrival.
                this.zone.run(() => subscriber.next(JSON.parse(data) as WhatsAppStatus));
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
