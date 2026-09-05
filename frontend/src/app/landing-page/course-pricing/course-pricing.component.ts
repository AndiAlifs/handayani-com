import { Component, OnInit } from '@angular/core';
import { CommonModule } from '@angular/common';
import { ApiService } from '../../core/services/api.service';
import { Course } from '../../core/models/course.model';
import { IconComponent, IconName } from '../../shared/components/icon/icon.component';
import { RevealDirective } from '../../shared/directives/reveal.directive';

@Component({
  selector: 'app-course-pricing',
  standalone: true,
  imports: [CommonModule, IconComponent, RevealDirective],
  templateUrl: './course-pricing.component.html',
  styleUrl: './course-pricing.component.css',
})
export class CoursePricingComponent implements OnInit {
  courses: Course[] = [];
  categories: string[] = [];
  activeCategory = '';

  constructor(private api: ApiService) {}

  ngOnInit(): void {
    this.api.getCourses().subscribe((courses) => {
      this.courses = courses;
      this.categories = [...new Set(courses.map((c) => c.category))];
      this.activeCategory = this.categories[0] || '';
    });
  }

  get filteredCourses(): Course[] {
    return this.courses.filter((c) => c.category === this.activeCategory);
  }

  setCategory(cat: string): void {
    this.activeCategory = cat;
  }

  formatPrice(price: number): string {
    return new Intl.NumberFormat('id-ID', {
      style: 'currency',
      currency: 'IDR',
      minimumFractionDigits: 0,
    }).format(price);
  }

  /** SVG icon key for a category (replaces the previous emoji map). */
  getCategoryIcon(cat: string): IconName {
    const icons: Record<string, IconName> = {
      Mengemudi: 'car',
      Menjahit: 'scissors',
      Komputer: 'laptop',
      'Bahasa Inggris': 'languages',
      'Bahasa Mandarin': 'languages',
    };
    return icons[cat] ?? 'book';
  }

  /** Short, truthful benefit line shown on each card. */
  getCategoryHighlight(cat: string): string {
    const map: Record<string, string> = {
      Mengemudi: 'Bebas ujian SIM · bimbingan sampai bisa',
      Menjahit: 'Sertifikat kompetensi · alat disediakan',
      Komputer: 'Praktik langsung · materi terarah',
      'Bahasa Inggris': 'Pengajar berpengalaman · kelas kecil',
      'Bahasa Mandarin': 'Pengajar berpengalaman · kelas kecil',
    };
    return map[cat] ?? 'Instruktur berpengalaman & bersertifikat';
  }

  getCourseImage(course: Course): string {
    if (course.category === 'Mengemudi') {
      if (course.specifics?.includes('Manual')) return 'assets/images/courses/manual.png';
      if (course.specifics?.includes('Matic')) return 'assets/images/courses/matic.png';
      if (course.specifics?.includes('Hybrid')) return 'assets/images/courses/hybrid.png';
    }
    if (course.category === 'Menjahit') return 'assets/images/courses/sewing.png';
    if (course.category === 'Komputer') return 'assets/images/courses/computer.png';
    if (course.category === 'Bahasa Inggris') return 'assets/images/courses/english.png';
    if (course.category === 'Bahasa Mandarin') return 'assets/images/courses/mandarin.png';
    return 'assets/images/courses/manual.png';
  }
}
