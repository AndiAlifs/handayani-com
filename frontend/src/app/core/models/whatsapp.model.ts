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
  status: 'pending' | 'sent' | 'delivered' | 'read' | 'failed';
  context: string;
  createdAt: string;
}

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
