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

  /** Who the other party is, resolved server-side when the row was written. */
  contactType?: WhatsAppContactType | null;
  contactName?: string | null;
  contactId?: number | null;
}

/**
 * Who a message was sent to or received from. A staff match reports their role,
 * so an instructor and a manager are distinguishable; 'lead' is a CRM prospect,
 * and 'unknown' means the number matched nobody on record.
 */
export type WhatsAppContactType =
  | 'student' | 'instructor' | 'manager' | 'employee' | 'lead' | 'unknown';

export const CONTACT_TYPES: readonly WhatsAppContactType[] = [
  'student', 'instructor', 'manager', 'employee', 'lead', 'unknown',
] as const;

/** Indonesian labels for the recipient column and filter. */
export const CONTACT_TYPE_LABELS: Record<WhatsAppContactType, string> = {
  student: 'Murid',
  instructor: 'Instruktur',
  manager: 'Manajer',
  employee: 'Pegawai',
  lead: 'Calon murid',
  unknown: 'Tidak dikenal',
};

/** queued: waiting for the send policy; blocked: not sent, the number opted out. */
export type WhatsAppMessageStatus = 'queued' | 'blocked' | 'pending' | 'sent' | 'delivered' | 'read' | 'failed';
export type WhatsAppMessageDirection = 'inbound' | 'outbound';

/** Indonesian labels for the message status pill and filter. */
export const MESSAGE_STATUS_LABELS: Record<WhatsAppMessageStatus, string> = {
  queued: 'Dalam antrean',
  blocked: 'Tidak dikirim',
  pending: 'Sedang dikirim',
  sent: 'Terkirim',
  delivered: 'Diterima',
  read: 'Dibaca',
  failed: 'Gagal terkirim',
};

/** Order of the status filter: not gone out yet first, then delivery steps. */
export const MESSAGE_STATUSES: readonly WhatsAppMessageStatus[] = [
  'queued', 'blocked', 'pending', 'sent', 'delivered', 'read', 'failed',
] as const;

/** Message-log query. Empty string on any field means "do not filter by it". */
export interface WhatsAppMessageFilter {
  phone: string;
  direction: '' | WhatsAppMessageDirection;
  status: '' | WhatsAppMessageStatus;
  context: string;
  contactType: '' | WhatsAppContactType;
  q: string;
}

export const EMPTY_MESSAGE_FILTER: WhatsAppMessageFilter = {
  phone: '', direction: '', status: '', context: '', contactType: '', q: ''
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
  // 'welcome' and 'student_link' are the automated student messages: the
  // registration greeting and a re-sent page link. Separate so a genuine new
  // student is distinguishable from someone who just lost their link.
  // 'lead_welcome' greets a prospect from the website sign-up form.
  'manual', 'chatbot', 'lead_welcome', 'welcome', 'student_link',
  'reminder', 'payslip', 'notification', 'upsell',
] as const;

/** Indonesian labels for the context column and filter. */
export const MESSAGE_CONTEXT_LABELS: Record<string, string> = {
  manual: 'Kirim manual',
  chatbot: 'Balasan Yani',
  lead_welcome: 'Sapaan calon murid',
  welcome: 'Sapaan murid baru',
  student_link: 'Tautan halaman murid',
  reminder: 'Pengingat kelas',
  payslip: 'Slip gaji',
  notification: 'Notifikasi',
  upsell: 'Penawaran tambahan',
};

/** A status or context the gateway may add later is shown as-is, not hidden. */
export function messageStatusLabel(status: string | null | undefined): string {
  if (!status) return '';
  return MESSAGE_STATUS_LABELS[status as WhatsAppMessageStatus] ?? status;
}

export function messageContextLabel(context: string | null | undefined): string {
  if (!context) return '';
  return MESSAGE_CONTEXT_LABELS[context] ?? context;
}
