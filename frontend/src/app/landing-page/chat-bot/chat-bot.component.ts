import { Component } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule } from '@ngx-translate/core';

interface ChatMessage {
  text: string;
  translationKey?: string;
  sender: 'user' | 'bot';
  time: string;
}

@Component({
  selector: 'app-chat-bot',
  standalone: true,
  imports: [CommonModule, FormsModule, TranslateModule],
  templateUrl: './chat-bot.component.html',
  styleUrl: './chat-bot.component.css'
})
export class ChatBotComponent {
  isOpen = false;
  messageText = '';
  messages: ChatMessage[] = [
    {
      text: '',
      translationKey: 'CHAT.GREETING',
      sender: 'bot',
      time: this.getCurrentTime()
    }
  ];

  private botResponseKeys = [
    'CHAT.REPLY_1',
    'CHAT.REPLY_2',
    'CHAT.REPLY_3',
    'CHAT.REPLY_4',
    'CHAT.REPLY_5'
  ];

  toggleChat(): void {
    this.isOpen = !this.isOpen;
  }

  sendMessage(): void {
    if (!this.messageText.trim()) return;

    this.messages.push({
      text: this.messageText,
      sender: 'user',
      time: this.getCurrentTime()
    });

    this.messageText = '';

    setTimeout(() => {
      const key = this.botResponseKeys[Math.floor(Math.random() * this.botResponseKeys.length)];
      this.messages.push({
        text: '',
        translationKey: key,
        sender: 'bot',
        time: this.getCurrentTime()
      });
    }, 800 + Math.random() * 700);
  }

  private getCurrentTime(): string {
    return new Date().toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' });
  }
}
