# X1-02 — Kullanıcıya göre ilk kullanım turu

> 9 Kasım 2026 düzeltmesi: Aşağıdaki ilk sürümün metin kartları kullanıcı tarafından yetersiz bulundu. Geçerli davranış artık gerçek alan/düğmeye bağlı, tıklama ve form girdisiyle ilerleyen rehberdir; açıklama slaytları kullanılmaz. Güncel kapsam ve kullanım [BIOINDEX-TANITIM-TURU.md](../../BIOINDEX-TANITIM-TURU.md) dosyasındadır. Plan Astra, ortak motor ve uygulama entegrasyonları Sol ile yürütüldü; ana ajan tarayıcı/görsel doğrulama ve paketlemeyi yaptı.

Yeni doğrulamalar: gerçek kişi arama ve hak inceleme, fatura kararı ve icmal onay kontrolü, sağlayıcı uygunluk sonucu, üye başvuru ve tarama bekleme; mobilde menü açma, alanı başka bir panelin örtmemesi, dinamik sayfa yüklenmesi ve yeniden boyutlandırmada hedefin görünür kalması. Otomatik iş kaydı oluşturulmaz; kullanıcı gerçek düğmeye bastığında gerçekleşen işlem sunucu sonucu üzerinden izlenir. Engelli/eksik hedefler ve olumsuz sonuçlar otomatik başarıya çevrilmez.

## İlk sürümün tarihsel kaydı

Kullanıcı geri bildirimi: mevcut yardım ekranları kavramları açıklıyor, fakat ilk kez kullanan birine nereden başlayacağını yeterince göstermiyor. Bu çalışma üç uygulamada atlanabilir bir başlangıç turu ekler. Sayfa yardımını ve kavram açıklamalarını korur; bütün ürün için eğitim ihtiyacının bittiği iddiasında bulunmaz.

## Davranış

- Oturum ve kurum seçimi tamamlandığında uygun başlangıç sayfasında 5–7 adımlı tur açılır.
- Yönetim turu kullanıcının mevcut yetkilerinden; sağlayıcı turu klinik, faturalama veya konaklama menülerinden üretilir. Üye turu haklar, konaklama ve geri ödeme adımlarını anlatır.
- Adımlar gerçek ekran adları, hazırlık bilgileri ve beklenen sonuçları kullanır. Kurum limiti, tutar, banka adı, kullanıcı adı veya kayıt kimliği sabitlenmez.
- İleri/Geri yalnızca açıklama adımlarını değiştirir. Ekran bağlantısı ancak açıkça tıklanınca çalışır. Tur veri oluşturmaz, göndermez veya karar vermez.
- Turu atla, Escape ve tamamla tercihi bu tarayıcıda hesap/kurum/uygulama/tur sürümü kapsamında hatırlanır. Başka cihazla eşitleme yoktur. Tarayıcı depolaması kapalıysa oturum belleği kullanılır.
- Yalnızca sunum tercihi saklanır; ad, e-posta, parola, oturum belirteci, izin listesi ve işlem içeriği saklanmaz.
- Yardım → Tanıtım turunu yeniden başlat, atlanan veya tamamlanan turu ilk adımdan açar. Yardım ve tur üst üste açılmaz.
- Kayıt ayrıntısı veya yeni kayıt bağlantısıyla gelen kullanıcı otomatik turla bölünmez. Sağlayıcının normal yeni-talep başlangıcı ilk girişte uygundur. Yalnızca icmal hazırlama yetkisi olan sağlayıcı için doğrudan form yerine güvenli başlangıç kartı vardır.
- Başlangıç kartındaki düğme icmal formunu kullanıcı isteğiyle açar; doğrudan icmal formu bağlantısında otomatik tur açılmaz.

## Kaynaklar

- Ortak davranış: `web/packages/ui/src/OnboardingTour.tsx`
- İçerik: `web/packages/i18n/src/locales/tour/tr.json` (İngilizce için Türkçe geri dönüş)
- Yetkiye göre seçim: her uygulamanın `src/tour.ts` dosyası; mevcut menü/erişim kuralları kullanılır.
- Entegrasyon: yönetim `layout/AppLayout.tsx`, sağlayıcı ve üye `App.tsx`.

## Doğrulama

Odaklı testler ilk açılış, StrictMode, hesap/kurum değişimi, depolama hatası, atlama/tamamlama, yeniden başlatma ve yetkili hedefleri kapsar. Playwright testleri üç uygulamada yeni giriş, yeniden yükleme sonrası tercih, Yardım üzerinden yeniden açma, adım gezme, ekran bağlantısı ve derin bağlantının bölünmemesini kontrol eder. 390 ve 1440 piksel, açık/koyu tema görüntüleri test çıktısında tutulur. Tur sırasında iş kaydı yazma isteği oluşmaması ayrıca kontrol edilir.

Eski iş akışı testleri başlangıç turunu açıkça atlayarak devam eder; üründe testlere özel kapatma mekanizması yoktur. Tasarım kontrolü, TypeScript, değişen dosyalarda lint/format ve üretim paketi kontrolü yayın hazırlığının parçasıdır.

## Sınır

Bu sürüm başlangıç rehberidir. Bütün formlarda alan bazlı yönlendirme, her iş akışının uygulamalı eğitimi ve aranabilir kapsamlı yardım merkezi ayrı geliştirmelerdir. Yetki kontrolü her zaman mevcut ekranlar ve sunucu tarafından yapılır; yardım görünürlüğü yetki vermez.
