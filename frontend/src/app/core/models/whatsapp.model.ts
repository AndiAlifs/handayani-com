export type WhatsAppSessionStatus =
  | 'STOPPED'
  | 'STARTING'
  | 'SCAN_QR_CODE'
  | 'WORKING'
  | 'FAILED';

export interface WhatsAppStatus {
  sessionName: string;
  status: WhatsAppSessionStatus;
  phoneNumber: string;
  pairedAt: string | null;
  lastSyncedAt: string;
}

export interface WhatsAppMessage {
  id: number;
  direction: 'outbound' | 'inbound';
  phoneNumber: string;
  messageType: string;
  content: string;
  status: WhatsAppMessageStatus;
  context: string;
  createdAt: string;
  /** Why a send failed, straight from WAHA. Present on failed rows only. */
  errorDetail?: string | null;
}

export type WhatsAppMessageStatus = 'pending' | 'sent' | 'delivered' | 'read' | 'failed';
export type WhatsAppMessageDirection = 'inbound' | 'outbound';

/** Message-log query. Empty string on any field means "do not filter by it". */
export interface WhatsAppMessageFilter {
  phone: string;
  direction: '' | WhatsAppMessageDirection;
  status: '' | WhatsAppMessageStatus;
  context: string;
  q: string;
}

export const EMPTY_MESSAGE_FILTER: WhatsAppMessageFilter = {
  phone: '', direction: '', status: '', context: '', q: ''
};

/** One frame off the dashboard event stream. */
export type WhatsAppEvent =
  | { type: 'status'; data: WhatsAppStatus }
  | { type: 'message'; data: WhatsAppMessage };

/** Where a live config value came from. "db" = saved in this UI, "env" = compose/.env. */
export type WhatsAppConfigSource = 'db' | 'env';

/**
 * The WAHA connection settings as the dashboard sees them. The two secrets are
 * never sent to the browser — only whether each one is set.
 */
export interface WhatsAppConfig {
  baseUrl: string;
  sessionName: string;
  apiKeySet: boolean;
  hmacKeySet: boolean;
  source: Record<'baseUrl' | 'apiKey' | 'hmacKey' | 'sessionName', WhatsAppConfigSource>;
}

/** A settings save. Blank apiKey/hmacKey means "leave the stored value alone". */
export interface WhatsAppConfigInput {
  baseUrl: string;
  sessionName: string;
  apiKey: string;
  hmacKey: string;
}

export interface WhatsAppConfigTest {
  ok: boolean;
  error?: string;
  sessionCount?: number;
  sessionExists?: boolean;
}

/**
 * Prepares a phone fragment for matching. Mirrors normalizePhoneQuery in the Go
 * gateway so a row arriving over the event stream is filtered exactly as the
 * server would have filtered it. Kept in sync by hand, the same way
 * waha.NormalizePhone mirrors handlers.normalizeWhatsApp.
 */
export function normalizePhoneQuery(s: string): string {
  const digits = (s || '').replace(/[^0-9]/g, '');
  return digits.startsWith('0') ? '62' + digits.slice(1) : digits;
}

/** Known message contexts, for the filter dropdown. */
export const MESSAGE_CONTEXTS = [
  'manual', 'chatbot', 'reminder', 'payslip', 'notification', 'upsell'
] as const;
