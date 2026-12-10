import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { TranslateLoader, TranslateModule, TranslateService } from '@ngx-translate/core';
import { ChatBotComponent } from './chat-bot.component';
import { BundledTranslateLoader } from '../../core/i18n/bundled-translate.loader';

describe('ChatBotComponent', () => {
  let fixture: ComponentFixture<ChatBotComponent>;
  let cmp: ChatBotComponent;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [ChatBotComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: BundledTranslateLoader } })],
    });
    TestBed.inject(TranslateService).use('id');
    fixture = TestBed.createComponent(ChatBotComponent);
    cmp = fixture.componentInstance;
    fixture.detectChanges();
  });

  const el = (): HTMLElement => fixture.nativeElement;

  it('starts closed with a greeting stamped with the time', () => {
    expect(cmp.isOpen).toBeFalse();
    expect(cmp.messages.length).toBe(1);
    expect(cmp.messages[0].sender).toBe('bot');
    expect(cmp.messages[0].time).toMatch(/\d{2}.\d{2}/);
    expect(el().querySelector('.chat-window')).toBeNull();
  });

  it('opens and closes from the toggle button and switches language live', () => {
    el().querySelector<HTMLButtonElement>('#chat-toggle')!.click();
    fixture.detectChanges();
    expect(cmp.isOpen).toBeTrue();
    expect(el().textContent).toContain('asisten virtual');

    TestBed.inject(TranslateService).use('en');
    fixture.detectChanges();
    expect(el().textContent).toContain('virtual assistant');

    cmp.toggleChat();
    expect(cmp.isOpen).toBeFalse();
  });

  it('ignores a blank message', () => {
    cmp.messageText = '   ';
    cmp.sendMessage();
    expect(cmp.messages.length).toBe(1);
  });

  it('echoes the visitor message, clears the box and replies after a delay', fakeAsync(() => {
    spyOn(Math, 'random').and.returnValue(0); // first canned reply, shortest delay
    cmp.toggleChat();
    fixture.detectChanges();
    cmp.messageText = 'Berapa biayanya?';
    el().querySelector<HTMLButtonElement>('#chat-send')!.click();
    expect(cmp.messageText).toBe('');
    expect(cmp.messages.map(m => m.sender)).toEqual(['bot', 'user']);
    expect(cmp.messages[1].text).toBe('Berapa biayanya?');

    tick(799);
    expect(cmp.messages.length).toBe(2);
    tick(1);
    fixture.detectChanges();
    expect(cmp.messages.length).toBe(3);
    expect(cmp.messages[2].sender).toBe('bot');
    expect(el().textContent).toContain('0821 9192 7620');
  }));
});
