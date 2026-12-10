# Çalışma alanını kaydırmayan yardım paneli — 11 Kasım 2026

## Değişiklik

Kullanıcının bildirdiği üst yardım bloğu, sayfa başlığını ve iş listesini aşağı itiyordu. `PageGuide` üç uygulamadan ve ortak bileşen dışa aktarımlarından kaldırıldı. Yardım, mevcut üst çubuktaki **Yardım** düğmesinden açılan sağ panelde bulunuyor. Panel sayfa akışının dışında açılır, kendi içinde kayar; Escape, kapatma düğmesi veya arka plana basarak kapanır. Klavye odağı yardım düğmesine döner.

Alan yanındaki kısa ipuçları, sayfaya özgü açıklamalar ve gerçek kontrollere yönlendiren işlem rehberleri korundu. O sayfayla eşleşen görev yoksa diğer görevler kapalı **Diğer rehberler** bölümündedir. Başvuru kayıtları yardımının adı ve metinleri ekranla uyumlu hale getirildi. Sağlayıcı üst çubuğundaki kurum rozeti telefonda daralabilir; tam kurum adı erişilebilir adında ve başlığında korunur.

## Doğrulama

- `tmp/full-acceptance-20261110/help-panel-browser-rc2.log`: **17/17 tarayıcı senaryosu geçti**. Yönetim, sağlayıcı ve üye ekranlarında 1440 ve 390 piksel genişliklerde kapalı/açık/kapalı yardım durumları ölçüldü. Başlık ve form/listenin konumu ve boyutu en fazla 1 piksel farkla sabit. Kullanıcının gösterdiği Başvuru kayıtları ekranında başlık, filtre, tablo/telefon kartları ayrıca ölçüldü.
- Panel içinde kaydırma sayfayı kaydırmıyor; yatay taşma yok; Escape sonrası odak geri dönüyor. Yardım açmak iş kayıtlarına yazmıyor. Mevcut giriş turları, sağlayıcı uygunluk akışı, üye belge akışı ve mali karar rehberi de bu koşuda geçti. Bunlar yerel sentetik tarayıcı senaryolarıdır.
- `help-panel-unit.log`: 9 dosyada 56 test geçti. Son görev filtreleme düzenlemesinden sonra `help-panel-unit-final.log`: 18 yardım testi geçti. Uygulama ve UI tip kontrolleri, ilgili ESLint/Prettier kontrolleri geçti.
- İlk tarayıcı koşusunda panelin giriş animasyonu tamamlanmadan yapılan kenar ölçümü başarısızdı; ölçüm animasyonun yerleşmesini bekleyecek şekilde düzeltildi. Sonraki koşu sağlayıcı telefon başlığında gerçek 9 piksellik taşmayı buldu; rozetin küçülebilmesi sağlandı. Başarısız koşular `help-panel-browser.log` ve `help-panel-browser-final.log` dosyalarında korunur.
- `help-panel-rc2-panel-package-verification.json`: statik Linux amd64 ikilisi, arşiv güvenliği ve teslim edilen kaynak arşivinden yeniden derleme geçti.
- `help-panel-rc2-manual-linux-smoke.json`: dış bağımlılıklar hazır değilken sağlık yanıtı 0,183 sn; üç arayüz açılıyor; hazır olmayan API 503; SIGTERM ile temiz kapanış 0,007 sn.

## Paket ve etkinleştirme

Paket: `20261111-help-panel-rc2`. Sunucu SHA-256: `54c6112a9c9d270d98df11a8d0a09caa818ae38a86ebc5f748479144e6ae761a`. RC1 adayı sunucuya yüklenmedi.

Paket 11 Kasım 2026 saat 08:47:37 Türkiye saatinde yalnız bioindex.net alanının `app/bin/server` dosyasına yüklendi; tamamı geri okunarak SHA-256 doğrulandı. İzin 755, boyut 41.578.656 bayt. Önceki `20261111-professional-help-rc2` ikilisi geri dönüş için korundu; `public_html` değişmedi. Yükleme makbuzu: `tmp/bioindex-deployment/help-panel-rc2-panel-upload-receipt.json` (**STAGED**, henüz etkin değil).

Yükleme sonrası `tmp/bioindex-deployment/help-panel-rc2-staging-live-check.json` sağlık ve hazır olma kontrollerinin başarılı olduğunu, etkin sürümün önceki `20261111-professional-help-rc2` olduğunu doğruladı. Kullanıcıdan CelikPanel → bioindex.net → Programlar → **Yeniden başlat** istendi. Yeni ortam değişkeni veya veritabanı değişikliği gerekmiyor.

Kullanıcının yeniden başlatmasının ardından 11 Kasım 2026 saat 09:24:00 Türkiye saatinde sağlık ve hazır olma kontrolleri geçti; üç uygulamanın canlı dosya özetleri `20261111-help-panel-rc2` ile eşleşti. Saat 09:24:28 itibarıyla `tmp/help-panel/verify-active.mjs` yönetim `/claims`, sağlayıcı `/portal/eligibility` ve üye `/uye/reimbursements` sayfalarında gerçek demo hesaplarıyla 1440 ve 390 piksel kontrollerini tamamladı: üst yardım bloğu yok; başlık ve kontrol konumu sabit; panel sınırları, Escape ile kapatma ve odağın dönüşü başarılı; iş kayıtlarına yazma yok. Yönetim ekranının canlı görüntüsü ayrıca incelendi.

Güncel durum **ACTIVE_VERIFIED**. Yükleme makbuzundaki STAGED yükleme anının tarihsel durumudur. Birleşik kanıt: `tmp/bioindex-deployment/help-panel-rc2-activation-receipt.json`; tarayıcı kanıtı: `tmp/help-panel/active-browser-receipt.json`. Bu kontrol yardım yerleşimi kapsamındadır; tüm iş akışlarının yeniden kabul testi değildir.
