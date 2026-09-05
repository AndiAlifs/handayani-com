import { Component, Input, ViewEncapsulation } from '@angular/core';

export type IconName =
  | 'car'
  | 'scissors'
  | 'laptop'
  | 'languages'
  | 'book'
  | 'clock'
  | 'shield-check'
  | 'star'
  | 'whatsapp'
  | 'check'
  | 'arrow-right'
  | 'award'
  | 'users'
  | 'calendar'
  | 'map-pin'
  | 'phone'
  | 'quote'
  | 'sparkles';

/**
 * Lightweight inline-SVG icon set (outline, Lucide-style). Replaces emoji used
 * as icons. Decorative by default (aria-hidden); pass a `label` to expose it.
 */
@Component({
  selector: 'app-icon',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  template: `
    @switch (name) {
      @case ('car') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 17H3v-5l2-5h11l3 5h1a2 2 0 0 1 2 2v3h-2"/><circle cx="7" cy="17" r="2"/><circle cx="17" cy="17" r="2"/><path d="M9 17h6"/></svg>
      }
      @case ('scissors') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M20 4 8.12 15.88M14.47 14.48 20 20M8.12 8.12 12 12"/></svg>
      }
      @case ('laptop') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="12" rx="2"/><path d="M2 20h20"/></svg>
      }
      @case ('languages') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a15 15 0 0 1 0 18M12 3a15 15 0 0 0 0 18"/></svg>
      }
      @case ('book') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"/></svg>
      }
      @case ('clock') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>
      }
      @case ('shield-check') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2 4 5v6c0 5 3.4 8.5 8 10 4.6-1.5 8-5 8-10V5l-8-3z"/><path d="m9 12 2 2 4-4"/></svg>
      }
      @case ('star') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="currentColor" stroke="none"><path d="M12 2.5l2.9 5.9 6.5.9-4.7 4.6 1.1 6.5L12 17.8 6.2 20.9l1.1-6.5L2.6 9.8l6.5-.9L12 2.5z"/></svg>
      }
      @case ('whatsapp') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="currentColor"><path d="M17.472 14.382c-.297-.149-1.758-.867-2.03-.967-.273-.099-.471-.148-.67.15-.197.297-.767.966-.94 1.164-.173.199-.347.223-.644.075-.297-.15-1.255-.463-2.39-1.475-.883-.788-1.48-1.761-1.653-2.059-.173-.297-.018-.458.13-.606.134-.133.298-.347.446-.52.149-.174.198-.298.298-.497.099-.198.05-.371-.025-.52-.075-.149-.669-1.612-.916-2.207-.242-.579-.487-.5-.669-.51-.173-.008-.371-.01-.57-.01-.198 0-.52.074-.792.372-.272.297-1.04 1.016-1.04 2.479 0 1.462 1.065 2.875 1.213 3.074.149.198 2.096 3.2 5.077 4.487.709.306 1.262.489 1.694.625.712.227 1.36.195 1.871.118.571-.085 1.758-.719 2.006-1.413.248-.694.248-1.289.173-1.413-.074-.124-.272-.198-.57-.347m-5.421 7.403h-.004a9.87 9.87 0 01-5.031-1.378l-.361-.214-3.741.982.998-3.648-.235-.374a9.86 9.86 0 01-1.51-5.26c.001-5.45 4.436-9.884 9.888-9.884 2.64 0 5.122 1.03 6.988 2.898a9.825 9.825 0 012.893 6.994c-.003 5.45-4.437 9.884-9.885 9.884m8.413-18.297A11.815 11.815 0 0012.05 0C5.495 0 .16 5.335.157 11.892c0 2.096.547 4.142 1.588 5.945L.057 24l6.305-1.654a11.882 11.882 0 005.683 1.448h.005c6.554 0 11.89-5.335 11.893-11.893a11.821 11.821 0 00-3.48-8.413z"/></svg>
      }
      @case ('check') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12 5 5L20 7"/></svg>
      }
      @case ('arrow-right') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14M13 6l6 6-6 6"/></svg>
      }
      @case ('award') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="8" r="6"/><path d="M8.5 13.5 7 22l5-3 5 3-1.5-8.5"/></svg>
      }
      @case ('users') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M23 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/></svg>
      }
      @case ('calendar') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="18" rx="2"/><path d="M16 2v4M8 2v4M3 10h18"/></svg>
      }
      @case ('map-pin') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 10c0 7-9 13-9 13s-9-6-9-13a9 9 0 0 1 18 0z"/><circle cx="12" cy="10" r="3"/></svg>
      }
      @case ('phone') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07A19.5 19.5 0 0 1 4.69 12 19.79 19.79 0 0 1 1.62 3.42 2 2 0 0 1 3.59 1h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7A2 2 0 0 1 22 16.92z"/></svg>
      }
      @case ('quote') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="currentColor" stroke="none"><path d="M14.017 21v-7.391c0-5.704 3.731-9.57 8.983-10.609l.995 2.151c-2.432.917-3.995 3.638-3.995 5.849h4v10h-9.983zm-14.017 0v-7.391c0-5.704 3.748-9.57 9-10.609l.996 2.151c-2.433.917-3.996 3.638-3.996 5.849h3.983v10h-9.983z"/></svg>
      }
      @case ('sparkles') {
        <svg [attr.width]="size" [attr.height]="size" [attr.aria-hidden]="label ? null : true" [attr.aria-label]="label" [attr.role]="label ? 'img' : null" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l1.9 4.8L18.7 9.7l-4.8 1.9L12 16.4l-1.9-4.8L5.3 9.7l4.8-1.9L12 3z"/><path d="M19 14l.8 2.2L22 17l-2.2.8L19 20l-.8-2.2L16 17l2.2-.8L19 14z"/></svg>
      }
    }
  `,
})
export class IconComponent {
  @Input({ required: true }) name!: IconName;
  @Input() size: number | string = 20;
  /** Accessible label; when omitted the icon is aria-hidden. */
  @Input() label?: string;
}
