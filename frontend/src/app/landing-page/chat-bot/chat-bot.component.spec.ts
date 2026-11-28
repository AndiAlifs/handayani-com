import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { TranslateLoader, TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { ChatBotComponent } from './chat-bot.component';

class FakeLoader implements TranslateLoader {
  getTranslation() { return of({}); }
}

describe('ChatBotComponent', () => {
  let fixture: ComponentFixture<ChatBotComponent>;
  let cmp: ChatBotComponent;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [ChatBotComponent, TranslateModule.forRoot({ loader: { provide: TranslateLoader, useClass: FakeLoader } })],
    });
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

  it('opens and closes from the toggle button', () => {
    el().querySelector<HTMLButtonElement>('#chat-toggle')!.click();
    fixture.detectChanges();
    expect(cmp.isOpen).toBeTrue();
    expect(el().textContent).toContain('asisten virtual');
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
    expect(cmp.messages.length).toBe(3);
    expect(cmp.messages[2].sender).toBe('bot');
    expect(cmp.messages[2].text).toContain('082191927620');
  }));
});
