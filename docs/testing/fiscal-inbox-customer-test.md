# Mali belge gelen kutusu müşteri akışı

**Durum: uygulanmamış manuel test adımları; test sonucu değildir.** Yalnızca yerel veya açıkça onaylanmış test ortamında kullanın.

## Sentetik örnek

[Sentetik UBL fatura XML'ini](fixtures/fiscal-review-invoice.xml) kullanın. Veriler uydurmadır; XML geçerli bir vergi belgesi değildir ve dijital imza içermez.

## Adımlar

1. Test ortamında finans hesabı **Fuat** ile oturum açın.
2. **Mali belge gelen kutusu** bölümünü açın.
3. **XML belgesi ekle** düğmesiyle formu açın; sağlayıcıyı ve örnek XML'i seçip yükleyin. Tarama temiz sonuçlandığında içe aktarın.
4. İçe aktarılan kaydı açın ve **doğrulanmamış** kaldığını kontrol edin. İçe aktarma `VALIDATED` durumuna, onaya veya ödenecek faturaya yol açmamalı.
5. **İcmal ve Ödeme → Faturalar → Yeni Fatura** yoluyla aynı sağlayıcı için şu bilgileri taşıyan manuel faturayı oluşturun: fatura no `TEST-FISCAL-2026-001`, tarih `2026-11-11`, para birimi `TRY`, net `100.00`, vergi `0.00`, ödenecek toplam `100.00`.
6. İçe aktarılan kaydı bu faturayla ilişkilendirin; görünümü yenileyip ilişkinin sürdüğünü doğrulayın. Ardından ilişkiyi kaldırın ve fatura ile kaynak kaydın durduğunu doğrulayın.
7. Aynı belgeyi yeniden içe aktarın veya aynı XML'i tekrar yükleyip deneyin. Her iki kaynak belgeye erişiminiz sürdüğü sürece var olan inceleme kaydı açılmalı; ikinci bir kayıt veya fatura oluşmamalıdır.

Bu akış fatura finansal durumunu değiştirmemeli veya para hareketi oluşturmamalı. Kaynak okuma yetkisinin iptali müşterinin değil, ayrı bir yönetici negatif yetki senaryosudur. Sentetik örnek vergi geçerliliği, imza, sağlayıcı kabulü veya dağıtım kanıtı değildir.
