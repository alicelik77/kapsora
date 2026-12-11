# Tam sentetik kabul sonuçları — 10.11.2026

## Kapsam ve genel durum

Hosted çalışma kimliği `ACCEPT_20261110_E8FB70F6`. RC2, kullanıcı yeniden başlatmasından sonra doğrulandı; aktif sürüm `20261110-full-acceptance-rc2` ([canlı sürüm kontrolü](../../tmp/bioindex-deployment/full-acceptance-rc2-staging-live-check.json)). Kabul kapsamlıdır ancak tüm olası iş akışı permütasyonlarını, tüm rol başına yazma senaryolarını veya kurumsal imzalı UAT'yi kapsadığı anlamına gelmez. Hosted sonuçlarla ayrı sentetik yerel veritabanındaki sonuçlar aşağıda ayrılmıştır.

Yazımlar yalnızca yeni sentetik kişiler, üyelikler, hesaplar ve bu kişilere ait kayıtlarla yapıldı. Yerel yatarak tedavi, ayakta tedavi, plan ve rol tarayıcı kontrolleri ayrı yerel test veritabanı/UI ortamında yürütüldü; mevcut yerel geliştirme veritabanı kullanılmadı. Gerçek banka/ERP bağlantısı, gerçek e-posta/SMS teslimatı ve yedekleme/geri yükleme yürütülmedi. Ödeme adımları uygulama içi sentetik kayıtlardır.

## A01–A18 kabul matrisi

| ID | Sonuç |
|---|---|
| A01 Oturum ve uygulama kapsamı | **KISMİ:** 17 ayrı hosted ve yerel rol hesabıyla giriş, aktif tenant, `/me`, uygulama ve izinli/ret GET sınırı doğrulandı. Parola değiştirme, oturum iptali/süresi ve tüm tenant geçiş varyantları tamamlanmadı. |
| A02 Roller, yetkiler ve davet | **KISMİ:** Hosted 17 rol hesabı için 18/18, yerelde 18/18 gerçek tarayıcı/HTTP kabul örneği geçti. Her rol için giriş, bağlam, izinli GET 200 ve ret GET 403 doğrulandı. Davet e-postası teslimi bu profilde kapalı olduğundan test edilmedi; rol başına tam yazma iş akışları da çalıştırılmadı. |
| A03 Kişi, üyelik ve içe aktarma | **PASS alt akış:** RC2 aktifken içe aktarma gerçek hosted UI ile yenileme workaround'u olmadan geçti: geçerli satır uygulandı, geçersiz doğum tarihi incelenip atlandı, kişi listesinde sonuç okundu (11,3 sn). Önceki RC1 denemesinde iki geçerli satırdan biri atlanmıştı; bu eski sonuç mükerrer saptama başarısı olarak sayılmaz. |
| A04 Plan, üyelik ve hak bakiyesi | **KISMİ:** Yerelde PROGRAM_MANAGER taslak oluşturdu, ayrı PLAN_PUBLISHER yayımladı, yeni üyeye 1.234,50 hak bakiyesi atandı; UI maker-checker akışı geçti (13,3 sn). Hosted'ta sağlık/konaklama/geri ödeme akışlarında hak rezervasyon, tüketim ve serbest bırakma ölçüldü. Plan yaşam döngüsünün tüm varyantları çalıştırılmadı. |
| A05 Katalog, sağlayıcı, sözleşme, kural ve fiyat | **KISMİ:** Yerel seçilmiş sağlayıcı, sözleşme, kural, taslak gizliliği ve maker-checker uygulama/HTTP testleri geçti. Hosted yayımlı yapılandırma salt okunur kullanıldı; yeni hosted yapılandırma yayınlanmadı. |
| A06 Talep yaşam döngüsü | **PASS alt akış:** Hosted düzeltme ve yeniden gönderim, ayrı iptal ve ret akışları geçti; ret sonrası hak bakiyesi değişmedi. |
| A07 Belge ve tarama | **PASS alt akış:** Temiz PDF tarandı, yetkili indirme bayt/hash'i eşleşti. Standart EICAR içeriği `INFECTED` işaretlendi ve indirme 409 ile reddedildi. PDF içine eklenmiş EICAR kontrolü `CLEAN` çıktı; gömülü içeriği algılama iddiası yapılmıyor. |
| A08 İş listesi ve bildirim | **PASS alt akış:** Sağlık incelemesi ve bildirim işlendi. IN-APP bildirimi bir kez kaydedildi; e-posta adresi olmadığından e-posta gönderimi bastırıldı. |
| A09 Ayakta tedavi | **PASS alt akış:** Hosted rapor gerektiren yol talep→temiz PDF→klinik karar→claim olarak tamamlandı ve tek hak tüketimi doğrulandı. Ayrıca yerelde raporsuz standart outpatient akışı geçti: taze kişiyle talep/onay/vaka/claim, bakiye ve tekrar kontrolleri; ayrı taze kişiyle otomatik onay ve manuel inceleme kontrolü geçti. Bunlar yerel sonuçlardır, hosted standart outpatient kanıtı değildir. |
| A10 Yatarak tedavi | **PASS yerel; hosted NOT_RUN:** Yerel tek sentetik vakada klinik yatış, uzatma ve erken taburcu; ardından önceden DRAFT claim'in UI üzerinden devamı geçti. Claim APPROVED ve invoice-ready; payer 800, üye 0; bakiye 18 kullanılabilir, 0 rezerve, 2 tüketilmiş; ledger tüketimi 2. Klinik akış 30,6 sn ve claim devamı 3,7 sn; bunlar tek birleşik vaka/akıştır. |
| A11 Claim incelemesi | **PASS alt akış:** Hosted sağlık claim'i klinik ve finansal onay aldı, faturaya hazırlandı. Konaklama claim'i de finansal onay aldı. Tüm ret/iade/mükerrer/kendi kaydı varyantları tamamlanmadı. |
| A12 Konaklama rezervasyonu | **PASS alt akış:** Hosted yeni üyeyle arama, fiyat teklifi, hold/onay, ücretsiz iptal, hak iadesi ve sağlayıcı bekleme listesi/tekrar kontrolleri geçti. HR rezervasyon denemesi 403 aldı ve bakiye değişmedi. |
| A13 Konaklama, giriş/çıkış ve kapasite | **PASS alt akış:** Hosted aynı gün konaklama, kupon, check-in/out ve claim akışı geçti. Yerel ayrılmış envanterde iki kişinin aynı son oda için yarışında 201/409; bekleme listesi teklif/kabul ve iptaliyle kapasite başlangıç durumuna döndü. Hosted kapasite yarışı/no-show tamamlanmadı. |
| A14 Fatura, batch ve ödeme | **PASS alt akış:** Tek hosted sağlık claim'i 400 tutarlı faturaya bağlandı. İki ayrı iç uygulama ödeme kaydı 150 ve 250 olarak girildi, toplam 400 ile settlement PAID oldu; fazla ödeme reddedildi. Bu iki claim değildir ve banka transferi değildir. |
| A15 Üye geri ödemesi | **PASS alt akış:** Hosted taze kişiye bağlı üye, 125,50 tutarlı geri ödemeyi gönderdi ve finansal incelemeye ulaştırdı. Ödeme emri ve PAID sonucu yetkili payer finansal inceleyicisi tarafından kaydedildi; üye PAID durumuna karar vermedi. Üye UI/API PAID sonucunu gösterdi; 125,50 hak tüketildi ve rezerve tutar sıfır kaldı. |
| A16 Ekstre, dışa aktarma ve mutabakat | **PASS alt akış:** RC2 üzerinde hosted ekstre gerçek CSV indirmesi ve bayt/hash kontrolü geçti (12,8 sn); telefon görünümü de gözlendi. Tek satır, fatura toplamı 400 ve açık tutar 0. |
| A17 Gizlilik ve kapsam | **PASS seçilmiş sınırlar:** HR klinik alanları ve belgeyi okuyamadı; üye başka kişinin bakiyesine erişemedi; ikili rol kendi lenslerini ayrı tuttu. Yerel ve hosted 17 rolün her birinde izinli/ret GET sınırı doğrulandı. Finansal dışa aktarmadaki tüm alanların klinik/kişisel kapsam matrisi tamamlanmadı. |
| A18 Ekran, telefon ve kalıcılık | **KISMİ:** Gerçek hosted UI'da sağlık, içe aktarma, konaklama, geri ödeme, ödeme ve CSV ekstre akışları çalıştı; bazı akışlar telefon görünümünde doğrulandı. Tam frontend testi 179 dosyada 1.318 testle geçti; önceki typecheck de başarılıydı. Yerel yeni üye onboarding UI akışı geçti, hosted RC3 üzerinde henüz çalıştırılmadı. Her kritik akışın masaüstü/telefon ve hata/yenileme varyantları tamamlanmadı. |

## 17 rolün kapsamı

Hosted ve yerel ortamda 17 ayrı sentetik rol hesabı oluşturuldu. Her tarayıcı kabul örneği giriş/tenant/app/rol bağlamını, izinli GET 200 yanıtını ve yasaklı GET 403 yanıtını kontrol etti. Hosted ve yerel kampanyalar ayrı ayrı 18/18 geçti. Son hosted tekrar `tmp/full-acceptance-20261110/roles-active-rc2-final.log` içinde 18/18 olarak kapanmıştır. Bu sonuç hesap ve okuma sınırlarını kanıtlar; 17 rolün her biri için tam iş akışı veya tüm izin kombinasyonlarını değil.

| Rol | Örneklenen sınır / iş akışı alt kapsamı |
|---|---|
| TENANT_ADMIN | Yönetim GET izinli; klinik GET reddedildi. |
| PROGRAM_MANAGER | Kişi GET izinli; sözleşme GET reddedildi. Yerel yeni plan taslağı oluşturma adımına katıldı. |
| PLAN_PUBLISHER | Program GET izinli; servis tanımı GET reddedildi. Yerel ayrı aktör olarak planı yayımladı. |
| CONTRACT_MANAGER | Sözleşme GET izinli; kural kümesi GET reddedildi. |
| CONTRACT_PUBLISHER | Sözleşme GET izinli; sağlayıcı GET reddedildi. |
| RULE_AUTHOR | Kural kümesi GET izinli; sözleşme GET reddedildi. |
| RULE_APPROVER | Kural kümesi GET izinli; program GET reddedildi. |
| MEDICAL_REVIEWER | Sağlık vaka GET izinli; settlement GET reddedildi. Hosted klinik karar akışında alt kapsamı yürütüldü. |
| FINANCIAL_REVIEWER | Claim GET izinli; sağlık vaka GET reddedildi. Hosted finans akışında alt kapsamı yürütüldü. |
| PAYER_APPROVER | Settlement GET izinli; sağlık vaka GET reddedildi. |
| AUDITOR | Dışa aktarma GET izinli; kişi GET reddedildi. |
| PROVIDER_ADMIN | Sağlayıcı GET izinli; sağlık vaka GET reddedildi. |
| PROVIDER_STAFF | Servis tanımı GET izinli; fatura GET reddedildi. Hosted sağlık talebi/raporu akışında alt kapsamı yürütüldü. |
| PROVIDER_BILLING | Claim GET izinli; sağlık vaka GET reddedildi. Hosted fatura/ekstre alt kapsamı yürütüldü. |
| PROVIDER_RESERVATION | Konaklama mülkü GET izinli; sağlık vaka GET reddedildi. Hosted sağlayıcı rezervasyon alt kapsamı yürütüldü. |
| SPONSOR_HR | Kişi GET izinli; belge GET reddedildi. Klinik ve rezervasyon sınırları ayrıca hosted'ta kontrol edildi. |
| MEMBER | Kendi kişi kaydı GET izinli; kişi dizini GET reddedildi. Hosted konaklama/geri ödeme alt kapsamı yürütüldü. |

Detaylar: [rol, kimlik ve yapılandırma kanıtı](full-role-config-acceptance-20261110.md), [sağlık ve klinik kanıtı](full-health-acceptance-20261110.md), [konaklama kanıtı](full-lodging-acceptance-20261110.md), [completion supplement](completion-supplement-results-20261110.md). Hosted davet e-postası kapalıdır; desteklenen manuel handoff e-posta teslimatı değildir. Desteklenen maker-checker onboarding UI/API akışı yerel Chromium ortamında geçti (`completion-onboarding-ui-4.log`, `local-onboarding-ui.json`); hosted RC3 aktivasyonu ve onboarding replay bekliyor. Önceki hosted üye senaryolarındaki fixture hesapları bu yeni onboarding akışının hosted kabulü sayılmaz.

## RC2 ve hosted ledger kapanışı

RC2 aktifken içe aktarma eski yenileme workaround'u olmadan geçti (`import-active-rc2.log`, 11,3 sn). Ekstre gerçek CSV indirmesi ve telefon görünümüyle geçti (`statement-active-rc2.log`, 12,8 sn). Owned test cohort'undaki dört özgün kişinin 12 hak hesabı ledger ile uzlaştırıldı: tüm rezerve bakiyeler 0, yabancı kontrol hesapları değişmedi; 12 eşzamanlı normal GET isteği 200 döndü, retry 0 (`ledger-active-rc2.log`, 10,6 sn; `hosted-ledger-closeout.json`). Bu sınırlı okuma burst'ü kapasite sertifikasyonu değildir.

RC2 kaynak/çıkarılmış ikili yeniden derleme, statik kontrol ve Linux sağlık başlatma doğrulamaları geçti. Aktif sürüm/hash kanıtı `tmp/bioindex-deployment/full-acceptance-rc2-staging-live-check.json` içindedir. Yoğunluk sırasında admission isteği için uygulanan sınırlı 503 düzeltmesi native testlerde geçti; burada büyük yük veya kapasite garantisi ölçülmedi. Sağlayıcı ekstre context düzeltmesi de test edildi ve aktif RC2'de gerçek CSV indirme geçti.

## Kalan sınırlar

- Desteklenen yeni MEMBER/PERSON onboarding akışı yerel UI ve native kontrollerde geçti; yeni hosted sürümde aktivasyon ve onboarding replay henüz doğrulanmadı. RC2 hosted üye testlerinde fixture hesapları kullanılmış olması hosted onboarding kanıtı değildir.
- Hosted davet e-postası teslimi bu sunucu profili için kapalı olduğundan test edilmedi.
- 17 rol için oturum ve GET izin/ret kontrolleri tamamlandı; bu sonuç rol başına 17 tam iş akışı veya tüm olası izin permütasyonları anlamına gelmez.
- Hosted yatarak tedavi, hosted oda kapasite yarışı/no-show ve her kritik akışın tam masaüstü/telefon negatif-state matrisi bu pakette tamamlanmadı.
- Gerçek dış ERP/banka aktarımı, e-posta/SMS teslimatı, yedekleme ve geri yükleme yapılmadı.


Doğrulanmış kapanış kaydı: [closeout.json](../../tmp/full-acceptance-20261110/closeout.json). Bu kayıt etkin sürümü, ikili/kaynak özetlerini, sekiz tamamlanmış kontrolün günlüklerini ve kapsam sınırlarını bir araya getirir.
