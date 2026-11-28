import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { IconComponent, IconName } from './icon.component';

@Component({
  standalone: true,
  imports: [IconComponent],
  template: `<app-icon [name]="name" [size]="size" [label]="label"></app-icon>`,
})
class HostComponent {
  name: IconName = 'car';
  size: number | string = 20;
  label?: string;
}

const ALL: IconName[] = ['car', 'scissors', 'laptop', 'languages', 'book', 'clock', 'shield-check', 'star',
  'whatsapp', 'check', 'arrow-right', 'award', 'users', 'calendar', 'map-pin', 'phone', 'quote', 'sparkles'];

describe('IconComponent', () => {
  beforeEach(() => TestBed.configureTestingModule({ imports: [HostComponent] }));

  function render(name: IconName, opts: { size?: number | string; label?: string } = {}) {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.componentInstance.name = name;
    if (opts.size !== undefined) fixture.componentInstance.size = opts.size;
    fixture.componentInstance.label = opts.label;
    fixture.detectChanges();
    return fixture.nativeElement.querySelector('svg') as SVGElement | null;
  }

  it('renders an svg for every icon name', () => {
    for (const name of ALL) {
      expect(render(name)).withContext(name).not.toBeNull();
    }
  });

  it('defaults to 20px and is hidden from screen readers without a label', () => {
    const svg = render('star')!;
    expect(svg.getAttribute('width')).toBe('20');
    expect(svg.getAttribute('height')).toBe('20');
    expect(svg.getAttribute('aria-hidden')).toBe('true');
    expect(svg.hasAttribute('role')).toBeFalse();
  });

  it('exposes a labelled icon as an image at the requested size', () => {
    const svg = render('whatsapp', { size: 32, label: 'WhatsApp' })!;
    expect(svg.getAttribute('width')).toBe('32');
    expect(svg.getAttribute('aria-label')).toBe('WhatsApp');
    expect(svg.getAttribute('role')).toBe('img');
    expect(svg.hasAttribute('aria-hidden')).toBeFalse();
  });

  it('renders nothing for an unknown name', () => {
    expect(render('nope' as IconName)).toBeNull();
  });
});
