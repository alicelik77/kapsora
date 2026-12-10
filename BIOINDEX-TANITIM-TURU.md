# bioindex.net — Ekran üzerinde işlem rehberi

## Güncel yayın durumu — continuation-rc1 etkin, salt-okunur kabul geçti

`20261110-continuation-rc1` 10.11.2026 04:45:16 UTC'de CelikPanel'e yüklendi ve geri okundu. Kullanıcının yeniden başlatmasının ardından 07:10:21 UTC kontrolü RC1'i etkin gösterdi; sağlık/readiness `ok`/`ready`, üç uygulamanın varlık hash'i eşleşti ve `restartRequired: false`. Bu paket günlük mutabakat ve dosya indirme düzeltmelerini içerir; tur kullanım adımları değişmedi. [Güncel canlı sürüm kontrolü](tmp/bioindex-deployment/continuation-staging-live-check.json), [yükleme makbuzu](tmp/bioindex-deployment/continuation-panel-upload-receipt.json). RC1'in gerçek sunucu salt-okunur kabulü 5 rol/58 masaüstü-telefon görünümünde geçti; bu sonuç dışa aktarma indirmesini veya iş yazımını kapsamaz.

### Tarihsel canlı tasarım — RC2, 10.11.2026 00:23 UTC

09.11.2026 21:59'da (Türkiye) `20261109-demo-usability-rc2` paketi `app/bin/server` yoluna yüklendi; izin `755`, 41218208 bayt ve tam geri okuma SHA-256 doğrulandı. Üye geri ödemelerinde istenen ve onaylanan tutarlar ayrıldı; eski kayıtlara ulaşma, hata sonrası yeniden deneme ve durumun sonraki adımı eklendi. Sağlayıcı başvuru ve vaka listelerinde durum/sayfa bağlamı korunur; telefon görünümü ve vaka bölümlerine doğrudan geçiş iyileştirildi. Belge doğrulaması başarısızken gönderim kapalı kalır. Yardım mevcut düğmeler ve işlem sırasıyla eşleştirildi; yardım kapanınca klavye odağı geri döner, tur açıldığında odağı çalmaz. Ay başı hakediş tarihi ve başarısız iş bırakma geri bildirimi düzeltildi. **10.11.2026 00:23:56 UTC** salt-okunur canlı kontrolünde etkin sürüm `20261109-demo-usability-rc2`, sağlık `ok`, readiness `ready`, üç uygulamanın varlık hash'leri eşleşmiş ve yeniden başlatma gerekmiyor. Kanıt: `tmp/bioindex-deployment/demo-usability-staging-live-check.json`. Mali kurallar ve erişim sınırları korunmuştur.

Önceki rehber sürümünün ve o tarihteki yayın durumunun ayrıntıları aşağıdadır.

Metin kartlarından oluşan ilk tur, gerçek alan ve düğmeleri gösteren işlem rehberiyle değiştirildi. `20261109-contextual-tour-rc2` paketi 9 Kasım 2026 saat 15:40 (Türkiye) itibarıyla sunucuya yüklendi ve dosyanın tamamı geri okunarak doğrulandı. O tarihte panelden yeniden başlatma bekleniyordu; tur daha sonra etkinleştirilerek `20261109-demo-usability-rc2` sürümüne dahil edildi.

## Kullanım

1. Girişten ve kurum seçiminden sonra başlangıç ekranında yetkilere uygun rehber açılır.
2. Çevresi belirginleştirilen gerçek bağlantıya veya düğmeye tıklayın. Alan gösteriliyorsa bilgiyi o alana girin; açıklama kutusundan devam edin.
3. Sonuç gösterilen adımlarda bilgiyi kontrol edin. Kayıt gerektiren adımlar, sunucu işlemi doğrulamadan ilerlemez.
4. **Turu atla** veya Escape ile kapatabilirsiniz. **Yardım → Tanıtım turunu yeniden başlat** ile yeniden açabilirsiniz.
5. Tercih hesap, kurum, uygulama ve rehber sürümü için bu tarayıcıda hatırlanır. Eski turu kapatmış olmak yeni işlem rehberini engellemez.

Rehber sizin yerinize bilgi doldurmaz, talep göndermez veya karar seçmez. Gerçek formun Kaydet/Devam düğmesine sizin basmanız normal uygulama işlemini gerçekleştirir.

## Bu sürümdeki yollar

- Yönetim: hak sahibi arama, sonuçtan kaydı açma, kişiyi doğrulama ve hak miktarlarını inceleme.
- Mali değerlendirme: icmal açma, fatura kararını inceleme ve kaydetme, toplamları karşılaştırma, icmal karar düğmesini gösterme.
- Sağlayıcı: üye arama/seçme, hizmet-tarih-miktar kontrolü, gerekirse program seçimi ve gerçek uygunluk yanıtı. Faturalama ve resepsiyon yetkilerinde ilgili işlem alanları kullanılır.
- Üye: geri ödeme formu, talep oluşturma, makbuz yükleme ve tarama durumu, uygunluk kapısı, hesap bilgisi ve taslak kaydı.
- Bu işlere yetkisi olmayan yönetim hesaplarında profil ve etkin izinler gösterilir.

Boş arama, eksik yetki, devre dışı düğme, tamamlanmamış belge taraması veya olumsuz talep sonucu başarı gibi gösterilmez. Rehber otomatik iş kararı vermez. Belge taraması ve talep sonucu, ilgili hizmetlerin gerçek durumuna bağlıdır.

Mobilde gizli menü gerekiyorsa önce menü düğmesi gösterilir. Açıklama kutusu hedef alanı kapatmadan yerleşir; sayfa verisi yüklendiğinde veya ekran boyutu değiştiğinde konumu yenilenir.

## Tarihsel RC2 yayın kaydı

`20261109-demo-usability-rc2` bioindex.net'de etkinleştirilmişti. RC3'ten önceki tasarım ve canlı kontrol kaydı olarak korunur.

RC2'nin etkinleştirilmesi `tmp/bioindex-deployment/demo-usability-staging-live-check.json` ile doğrulanmıştı.

## Doğrulama kaydı

- Yardım/tur, giriş ve mevcut iş akışları için 100 testlik odaklı koşu başarılı. Son ortak motor ve koşullu program seçimi kontrolleri ayrıca 16 testle geçti.
- Üç uygulamadaki 10 tarayıcı senaryosu geçti. Dolu hak hesabı için ek bir senaryo ve tur açıkken Yardım'a geçiş için üç uygulama kontrolü de geçti.
- Masaüstü/telefon ve açık/koyu tema görüntüleri incelendi. Hedefi açıklama, sabit panel veya bildirimin örtmediği denetlendi.
- TypeScript, ESLint, değişen dosyalarda biçimlendirme ve tasarım kontrolü başarılı.
- Statik Linux amd64 dosyası ve kaynak arşivi doğrulandı; arşivden yeniden derleme başarılı. Linux açılış, üç gömülü arayüz ve SIGTERM kapanışı geçti.

Dosya: `app/bin/server`, izin `755`, boyut `41054368` bayt.
SHA-256: `948377315144232cae9debe77a478fb7c29a3b3f8c0724c426701358c4206fa4`.
Son etkin sürümün geri dönüş kopyası: `/3/app/bin/server.rollback-20261109-onboarding-rc2`.
Toplu kanıt: `tmp/bioindex-deployment/contextual-tour-closeout.json`.
Örnek ekranlar: `tmp/bioindex-deployment/contextual-tour-evidence/`.

Bu sürüm, yukarıdaki başlangıç işlerini uygulama üzerinde öğretir; bütün ekranların ve bütün görevlerin eğitiminin tamamlandığı iddia edilmez.
