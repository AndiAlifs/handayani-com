export type StudentStatus = 'lead' | 'active' | 'completed';

export interface StudentCrm {
  id: number;
  name: string;
  phone: string;
  courseId: number;
  courseName: string;
  status: StudentStatus;
  progressScore: number; // 0-100
  notes: string;
  /** 'website' for the landing-page sign-up form, 'manual' for staff entries.
   *  Set by the gateway on create; the dashboard never writes it. */
  source?: 'manual' | 'website';
  createdAt: Date;
}

/** What the landing page's sign-up form sends to POST /api/public/leads. */
export interface LeadSignupInput {
  name: string;
  whatsapp: string;
  /** 0 = "not sure yet". */
  courseId: number;
  /** Honeypot: hidden from people, so only a bot fills it. */
  website: string;
}

export interface LeadSignupResult {
  ok: boolean;
  /** True when Yani's greeting was queued (the lead_welcome notification is
   *  on and the number has not opted out). Queued, not yet delivered. */
  messageQueued: boolean;
}
