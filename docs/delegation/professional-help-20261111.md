# Profesyonel uygulama içi yardım — 11 Kasım 2026

## Kullanıcıya görünen davranış

Sayfa üstündeki yardım alanı, bulunulan ekranın amacını kısa ve sürekli görünür tutar. “Nasıl kullanılır” bölümü açıldığında sayfa amacı, varsa adımlar, ipuçları ve uyarılar gösterilir. Bu özel rehber metadata’sı yoksa mevcut bölüm, işlem ve durum açıklamaları kullanılır; yararlı içerik yoksa genişletme gösterilmez. Başlıktaki `?` düğmesi aynı sayfanın ayrıntılı yardım çekmecesini açar; burada bölümler, işlemler ve durum açıklamaları da yer alır. Yinelenen açıklamalar tekrarlanmaz. Yardım içeriği Türkçe ve İngilizce kaynaklarda bulunur.

İlk uygun ana sayfa ziyaretinde başlangıç turu açılır; kullanıcı turu atlayabilir, tamamlayabilir veya daha sonra Yardım’dan yeniden başlatabilir. Atla/tamamla tercihi tarayıcıda kullanıcı, kiracı, uygulama ve tur sürümüne göre tutulur. Doğrudan bir derin bağlantı tur tarafından kesilmez.

Yardım çekmecesinde ilgili izinleri olan kullanıcılara sayfayla eşleşen işlem kılavuzları sunulur. Kılavuz adımları gerçek form alanlarını, düğmeleri veya sonuçları hedefler; kullanıcıdan alanı doldurması, işlemi yapması ya da sonucu incelemesi beklenir. Eylem kılavuzu otomatik olarak iş kararı vermez. Seçili kılavuz hesap, kiracı, izinler veya görev uygunluğu değiştiğinde sıfırlanır. O anda bir kayıt ayrıntısı açıksa kılavuz, o kayda uygun sonraki adımdan başlayabilir.

## Kapsam

Sayfa eşlemesi ve Türkçe içerik JSON’ları üzerinden, rotalara bağlı benzersiz sayfalar sayıldı. “Özel rehber” en az bir `guideSteps`, `tips` veya `cautions` kaydı bulunan sayfadır. Diğer sayfalarda genişletilmiş yardım mevcut bölüm, işlem ve durum açıklamalarını kullanır; bunlar rehbersiz veya yalnızca amaç metni olan sayfalar değildir.

| Uygulama | Eşlenmiş rota / benzersiz sayfa | Özel rehber | Mevcut açıklamaları kullanan |
|---|---:|---:|---:|
| Üye | 7 / 7 | 7 | 0 |
| Sağlayıcı | 22 / 22 | 7 | 15 |
| Backoffice | 68 / 68 | 6 | 62 |

Toplam 97 eşlenmiş benzersiz sayfanın 20’sinde özel adım/ipucu/uyarı metadata’sı, 77’sinde mevcut sayfa açıklamalarını kullanan genişletilmiş yardım vardır. Özel rehber sayfaları: Üye’de `home`, `search`, `bookings`, `booking`, `reimbursements`, `reimbursementNew`, `reimbursement`; Sağlayıcı’da `newRequest`, `request`, `eligibility`, `invoiceNew`, `invoice`, `batchNew`, `batch`; Backoffice’te `claim`, `reimbursement`, `adminInvitations`, `adminInvitation`, `memberInvitations`, `memberInvitation`.

Backoffice’te izin ve kullanıcı kapsamına göre sunulan altı işlem kılavuzu: üye daveti oluşturma ve bağımsız inceleme, sözleşme sürümü yayımlama, geri ödeme inceleme ve ödeme kaydı, sağlık hizmeti talebini tıbbi inceleme. Rota bağlamına göre uygun kılavuzlar öne alınır. Üye ve Sağlayıcı uygulamalarında mevcut ilk kullanım turları bulunur; bu, her rota için işlem kılavuzu bulunduğu anlamına gelmez.

## Doğrulama durumu

- **Mevcut RC8 müşteri kabul temel çizgisi:** Daha önce tamamlandı. Bu temel çizgi profesyonel yardım değişikliklerinin etkin dağıtımda olduğunu göstermez.
- **Paket:** `20261111-professional-help-rc2` derlendi. Önceki RC1 metin sadeleştirmesinden önceki adaydı ve sunucuya yüklenmedi. RC2'nin statik Linux amd64 ikilisi, güvenli kaynak arşivi ve arşivden yeniden derleme kontrolleri geçti. Yükleme ve etkinleştirme ayrı olarak aşağıda kaydedilir.
- `tmp/full-acceptance-20261110/professional-help-frontend-suite-bounded.log`: sınırlandırılmış tam ön yüz paketi **180 dosya / 1.331 test geçti** (663,40 sn; çıkış kodu 0). Bu paket ilgili kullanıcı arayüzü ve rol senaryolarını kapsar; tüm sistem için genel bir doğruluk iddiası değildir.
- `tmp/full-acceptance-20261110/professional-help-copy-unit.log`: son yardım metni değişikliklerinden sonraki odaklı birim paketi **4 dosya / 25 test geçti**. `professional-help-copy-browser.log`: sayfa yardım metinleri için **5 tarayıcı testi geçti** (26,2 sn).
- Daha geniş önceki yardım koşuları da geçti: `professional-help-browser-final2.log` **16/16**, `professional-help-final-focus.log` **9 dosya / 57 test**. Bunlar son metin sadeleştirme değişikliğinden öncedir.
- `professional-help-format-final.exit`, `professional-help-typecheck-final.exit` ve `professional-help-lint.exit` sonuç kodları `0`.
- Son metin sadeleştirmesi 15 amaç açıklamasını daha doğrudan kullanıcı diliyle değiştirdi; işlem mantığı değişmedi.
- `tmp/bioindex-deployment/professional-help-rc2-manual-linux-smoke.json`: dış bağımlılıklar olmadan sağlık yanıtı 0,225 sn; üç gömülü arayüz açılıyor; hazır olmayan API 503 dönüyor; SIGTERM kapanışı 0,007 sn ve çıkış kodu 0.
- `tmp/bioindex-deployment/professional-help-rc2-panel-package-verification.json`: statik ELF ve arşivden derleme geçti; 1.965 kaynak dosyası. Sunucu SHA-256: `7acc045d773c5116ef9df9f9a4530e2a6b8b014fa04f1a4a9400d8cbf2105feb`.

## Sunucuya yükleme ve etkinleştirme

`20261111-professional-help-rc2` 11 Kasım 2026 saat 01:53:06 Türkiye saatinde yalnızca bioindex.net alanının `app/bin/server` dosyasına yüklendi. Boyut 41.586.848 bayt, izin 755; tamamı geri okunarak SHA-256 doğrulandı. Dağıtım bilgileri ikili dosyada ve kaynak arşivinde bulunmadı. `public_html` değişmedi. Önceki RC8 ikilisi `app/bin/server.rollback-20261111-completion-rc8` olarak korundu.

- Tarihsel yükleme kaydı: `tmp/bioindex-deployment/professional-help-rc2-panel-upload-receipt.json` — yükleme anında **STAGED**. Bu makbuz sonradan değiştirilmedi.
- Kullanıcı yeniden başlattıktan sonra 11 Kasım 2026 saat 08:27:44 Türkiye saatindeki kontrolde sağlık ve hazır olma yanıtları başarılı; üç uygulamanın dosya özetleri **20261111-professional-help-rc2** ile eşleşiyor; `restartRequired: false`.
- Saat 08:29:42 itibarıyla etkin site üzerinde sözleşme yayımlayıcısı, sağlayıcı ve üye hesaplarıyla üç sayfada 1440 ve 390 piksel genişliklerde sayfa ipuçları, yardım çekmecesi, gerçek kontrolü işaretleyen rehber ve Escape ile kapatma doğrulandı. İş kaydı yazılmadı. Bu kontrol rehberin açılmasını doğrular; yeni bir mali veya tıbbi karar kabul testi değildir.
- İlk canlı kontrol betiği yönetici hesabında sözleşme yayımlama rehberi beklediği için başarısızdı; bu hesapta ilgili izin bulunmuyordu. Ürün yetkisi değiştirilmedi. Doğru, önceden ayrılmış CONTRACT_PUBLISHER hesabıyla tekrar kontrol geçti. İlk koşu `professional-help-active-browser.log`, başarılı koşu `professional-help-active-browser-2.log` dosyalarında korunur.
- Etkinleştirme kanıtı: `tmp/bioindex-deployment/professional-help-rc2-activation-receipt.json` — **ACTIVE_VERIFIED**. Tarayıcı kanıtı: `tmp/professional-help/active-browser-receipt.json`. Bu paket için yeniden başlatma veya ayar işlemi kalmadı.
