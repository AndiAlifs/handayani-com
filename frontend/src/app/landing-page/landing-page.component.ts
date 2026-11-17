import { Component } from '@angular/core';
import { HeroSectionComponent } from './hero-section/hero-section.component';
import { CoursePricingComponent } from './course-pricing/course-pricing.component';
import { InstructorScheduleComponent } from './instructor-schedule/instructor-schedule.component';
import { SimMechanismComponent } from './sim-mechanism/sim-mechanism.component';
import { ChatBotComponent } from './chat-bot/chat-bot.component';
import { CtaFooterComponent } from './cta-footer/cta-footer.component';

import { VideoTestimonialComponent } from './video-testimonial/video-testimonial.component';
import { InstagramFeedComponent } from './instagram-feed/instagram-feed.component';
import { LandingCatalogService } from './landing-catalog.service';

@Component({
  selector: 'app-landing-page',
  standalone: true,
  imports: [
    HeroSectionComponent,
    CoursePricingComponent,
    InstructorScheduleComponent,
    SimMechanismComponent,
    VideoTestimonialComponent,
    InstagramFeedComponent,
    ChatBotComponent,
    CtaFooterComponent
  ],
  // One catalogue for the page, shared by the pricing tabs and the sign-up
  // form. Provided here rather than in root so it is refetched per visit.
  providers: [LandingCatalogService],
  templateUrl: './landing-page.component.html',
  styleUrl: './landing-page.component.css'
})
export class LandingPageComponent {}
