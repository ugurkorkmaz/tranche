# RFC-0001 (v1.0.0): `tranche` — Tek Kuruluşlu, Modül-İzole Tasarruf Finansman & Havuz Çekirdeği

* **Proje Adı:** `tranche`
* **Durum:** Kilitlendi / Onaylı (Kod, DDL ve `.proto` öncesi referans sözleşme)
* **Hedef:** Açık kaynak, kendi altyapısında (self-hosted) çalışan, demo modunda kendi kendine yeten tasarruf finansman ve sıralı havuz çekirdeği
* **Teknoloji Yığını:** Go, PostgreSQL, gRPC, gRPC-Gateway, `cel-go`
* **Mimari Tip:** Tek kuruluşlu (single-org) **modüler monolit** + **modül başına izole PostgreSQL şeması** (Temporal, K3s ve mikroservis yükü dışarıda)

---

## 1. Özet ve Ürün Amacı

`tranche`, bir kuruluşun (şirket, kooperatif, kapalı yapı veya simülasyon/test ortamı) kendi sunucularında uçtan uca çalıştırabileceği açık kaynak bir **tasarruf finansman ve sıralı havuz çekirdeğidir**.

Sistem "basit bir banka klonu" değildir. Asıl odağı; katılımcı havuzları, kura/sıra/erken/parçalı teslimat kuralları, enflasyon/tutar revizyonları, hibrit likidite dengeleme (iç tampon → dış kaynak köprüsü → kontrollü teslimat erteleme → kuyrukta bekletme), çekirdek teminat/temerrüt takibi ve değişmez çift kayıtlı muhasebedir.

---

## 2. Kapsam ve Sınırlar

### 2.1 Kapsam İçi (Core)
* **Tek kuruluş modeli:** Çoklu-tenant (`tenant_id` izolasyonu, kiracı onboarding/billing) yoktur. Şubeler yalnızca operasyonel/raporlama boyutu olarak `branch_id` ile taşınır.
* **Tüm teslimat modelleri:** Çekilişli (kura), sıralı/sabit, erken teslimat (hedef/teminat/puan tetikli), parçalı/ara teslimat ve revizyonlu/endeksli teslimat.
* **Hibrit likidite şelalesi:** İç tampon → Dış kaynak (köprü) → Kontrollü teslimat erteleme → Kuyrukta bekletme.
* **Çekirdek teminat ve temerrüt:** Teslimat öncesi/sonrası teminat, ipotek/bloke durumları, gecikme takibi ve yaptırım akışı.
* **Esnek politika motoru:** `cel-go` ile sandboxed, versiyonlu ve danışman/yönetici tarafından yapılandırılabilir kural değerlendirme.
* **Demo ve simülasyon modu:** Sanal saat (`tick`/`fast_forward`), sentetik katılımcı profilleri, deterministik seed, stres senaryoları ve invariant denetimi.
* **İstemci ve API:** gRPC iç/servis kontratı, gRPC-Gateway REST/JSON katmanı.

### 2.2 Bilinçli Kapsam Dışı (v1.0.0)
* Hukuki lisans yönetimi, e-Devlet entegrasyonu, KYC/kimlik doğrulama, ıslak/e-imza.
* Gerçek banka/POS/FAST tahsilat altyapısı (yalnızca adaptör arayüzü tanımlanır; demo modunda simüle edilir).
* Çoklu-tenant SaaS faturalama ve dağıtık mikroservis/K3s/Temporal orkestrasyonu.

---

## 3. Değişmez İlkeler (Invariants)

1. **Sayısal determinizm:** `float32`/`float64` yasaktır. Tüm parasal alanlar ölçeklenmiş tamsayı (`int64` veya `numeric(38,0)`) ve açık para birimi/ölçek bilgisiyle taşınır.
2. **Defter değişmezliği:** Yevmiye kayıtları silinmez veya `UPDATE` ile değiştirilmez; hatalar ters/telafi kaydıyla kapatılır.
3. **Hesap izolasyonu:** Havuz nakdi ile organizasyon ücreti, tampon, köprü borcu ve teminat/bloke kalemleri aynı bakiyede karıştırılmaz.
4. **Likidite korunumu:** Her dönem kapanışında nakit girişleri, köprü kullanımları/geri ödemeleri, erken çıkış iadeleri ve ödenen teslimatlar mutabakat toleransı içinde eşitlenir.
5. **Sözleşme ve kural izi:** Her tahsisat, erteleme, kesinti, devir ve temerrüt olayı `policy_version` ve açık `reason_code` taşır.
6. **İdempotency:** Harici/iç tüm mutasyon komutları (`idempotency_key`) tekrar çalıştırıldığında aynı sonucu üretir; çift tahsisat veya çift kayıt oluşturmaz.

---

## 4. Mimari ve Modül Sınırları

`tranche` tek bir Go binary'si olarak derlenir ve dağıtılır (modüler monolit). Paketler arası bağımlılık yönü tek yönlüdür; döngüsel import yasaktır.

```text
internal/
├── runtime/       # Sanal saat (virtual clock), PG state machine, outbox, lease worker, audit log
├── ledger/        # Çift kayıtlı defter, idempotency, mutabakat (reconciliation)
├── policy/        # cel-go derleme, versiyonlama, AST/maliyet sınırı, eval context
├── pool/          # Grup/kota yaşam döngüsü, teslimat stratejileri, revizyon, çıkış, devir
├── liquidity/     # Hibrit şelale: reserve -> bridge -> slip -> hold
├── collateral/    # Teminat/ipotek durum makinesi, temerrüt ve takip
└── simulator/     # Demo veri üretici, stres senaryoları (prod'da devre dışı)
```

### Modüller Arası İletişim Kuralı
* **Doğrudan cross-schema SQL / `JOIN` yasaktır.**
* Modüller birbirine net Go arayüzleri üzerinden çağrı yapar.
* Asenkron yan etkiler (bildirim, dış adaptör, projeksiyon yenileme) ana iş ile **aynı PostgreSQL transaction'ı içinde yazılan `outbox`** kayıtlarıyla tetiklenir.
* Süreç orkestrasyonu ve zamanlama PostgreSQL tabanlı **state machine + outbox + lease worker** ile yürütülür.

---

## 5. Veritabanı Mimarisi: Modül Başına İzole Şema

Tek PostgreSQL veritabanı kullanılır; ancak her modül kendi izole şemasına sahiptir. Bağlantı/transaction sınırında `SET LOCAL search_path` disiplini uygulanır.

| Şema | Sorumluluk Alanı | Temel Varlıklar |
| :--- | :--- | :--- |
| `ledger` | Muhasebe çekirdeği | `accounts`, `transactions`, `entries`, `idempotency_keys`, `snapshots` |
| `pool` | Grup, kota ve teslimat | `pools`, `quotas`, `schedules`, `allocations`, `revisions`, `exits`, `transfers` |
| `liquidity` | Tampon, köprü, erteleme | `reserves`, `bridge_facilities`, `bridge_tranches`, `slip_events` |
| `collateral` | Teminat ve temerrüt | `collaterals`, `liens`, `valuations`, `defaults`, `actions` |
| `policy` | `cel-go` kuralları | `policies`, `policy_versions`, `eval_traces` |
| `runtime` | Altyapı ve demo | `virtual_clock`, `outbox_events`, `audit_logs`, `branches`, `sim_runs` |

* **Şube ayrımı:** `branches` referansı raporlama ve filtreleme için `branch_id` olarak taşınır; şema bölünmesi yapılmaz.
* **Demo izolasyonu:** Simülasyon koşuları ayrı bir veritabanında/izole çalışma alanında tutulur; üretim şemalarına dokunmaz.

---

## 6. Alt-Defter (Chart of Accounts) Modeli

`ledger` çift kayıtlı (double-entry) çalışır. Her işlemde `SUM(debit) == SUM(credit)` zorunludur.

* `pool_cash` — Katılımcı havuz nakdi (teslimatların ana kaynağı)
* `org_fee_receivable` / `org_fee_revenue` — Organizasyon, hizmet ve devir ücretleri
* `reserve_buffer` — Gecikme ve dalgalanma tamponu (şelalenin 1. adımı)
* `bridge_payable` / `bridge_clearing` — Dış kaynak köprü borcu ve takas hesabı (şelalenin 2. adımı)
* `bridge_fee_expense` — Köprü kullanım maliyeti (politika kuralına göre ilgili tarafa yansıtılır)
* `escrow_collateral` — Teminat/bloke izleme hesabı
* `exit_settlement` — Erken çıkış, devir ve iade mutabakat hesabı
* `opening_balance_equity` — Legacy havuzların onaylı açılış bakiye denkleştirme özkaynağı
* `pool_retained_surplus` — Erken çıkışta rezerve aktarılan kesinti kaynaklı havuz dağıtılmamış fazlası

---

## 7. Teslimat Motoru ve Hibrit Likidite Şelalesi

Tüm teslimat türleri tek bir `AllocationPlan` çıktısı üretir (`quota_id`, `period`, `amount`, `funding_mix`, `conditions`, `policy_version`):

* **Çekilişli (Lottery):** Tohumlu (seed), denetlenebilir kura.
* **Sıralı / Sabit (Sequential):** Kota/kayıt sırasına göre deterministik teslimat.
* **Erken Teslimat (Accelerated):** Birikim oranı, teminat/kefalet veya puan koşulu CEL ile doğrulandığında teslimat öne çekilir.
* **Parçalı / Ara Teslimat (Split):** Tek seferlik ödeme yerine ara dilim/köprü destekli parça teslimat.
* **Revizyonlu / Endeksli:** Geçmiş kayıtlar bozulmadan hedef tutar ve kalan taksit/vade güncellenir.

### Dönem Kapanışı Şelalesi
Dönem `t` kapanışında `required_payouts > available_pool_cash` ise açık şu sırayla kapatılır:

1. **İç Tampon (`reserve_buffer`):** Önceden ayrılmış likidite rezervi kullanılır.
2. **Dış Kaynak / Köprü (`bridge_tranches`):** Politika tavanı, vade ve maliyet kuralları uygunsa eksik dilim açılır (`FUNDED_BY_HYBRID_BRIDGE`).
3. **Kontrollü Erteleme (`slip_events`):** Limit/maliyet aşılırsa kilitli/garantili olmayan uygun kotaların `target_period` değeri `Δt` kaydırılır (`SLIPPED_RESCHEDULED`).
4. **Kuyrukta Bekletme (`ON_HOLD`):** Hiçbir katman açığı kapatamıyorsa tahsisat askıya alınır; defter tutarsızlığı üretilmez.

### Geri Ödeme Önceliği (Waterfall Repayment)
Sonraki dönemlerde havuz fazlası doğduğunda yeni teslimat açılmadan önce:
1. Dış köprü borcu ve maliyeti kapanır.
2. Ertelenmiş/bekleyen taahhütler öncelik sırasına göre dengelenir.
3. Gerekirse `reserve_buffer` yeniden beslenir.

---

## 8. Çıkış, Devir, Revizyon ve Temerrüt (Danışman Esnekliğinde)

Tüm ince kurallar koda gömülmez; `cel-go` politikaları ve operasyonel parametrelerle danışman/yönetici tarafından yapılandırılır.

### 8.1 Erken Çıkış (`EARLY_EXIT`)
* **İade tabanı:** Katılımcının ödediği ana para birikimi üzerinden hesaplanır; gerçekleşmemiş gelecek dönem taahhütleri iadeye girmez.
* **Ödeme planı:** Hem **tek seferde (lump-sum)** hem de **taksitli** yapılabilir. Taksit planı; likidite-tetikli (havuz açıldıkça), sabit aylık takvimli veya üst vade sınırlı (`max_months`) karma modelde ayarlanır.
* **Teslimat sonrası çıkış:** Teminat/bloke kapatma ve kalan borç tasfiyesi şartına bağlanır; teminat kapanmadan onay verilmez.
* **Muhasebe izi:** Kesinti tutarı `pool_cash` içinde bırakılmaz; onaylı dengeli kayıtla `reserve_buffer` ve `pool_retained_surplus` kalemlerine aktarılır ve operasyonel rezerv mevcudiyetini artırır. Gerçek toplu (lump-sum) ödeme akışı eklenene kadar `LUMP_SUM` çıkış talepleri reddedilir.

### 8.2 Kota Devri (`TRANSFER`)
* **Koşullar ve miras:** Devreden kotanın borç/gecikme durumu ve devralanın uygunluğu CEL ile doğrulanır. `quota_id` korunur; `target_period` ve teslimat stratejisi politika izin veriyorsa aktarılır.
* **Teminat aktarımı:** Teslimat yapılmış bir kotanın devrinde mevcut teminat/bloke yeni tarafa geçmeden veya eşdeğer teminat tanımlanmadan devir tamamlanmaz.
* **Devir ücreti (`TRANSFER_FEE`):** Esnektir; sıfır, sabit tutar, birikim/hedef oranı veya kademeli formül (üst/alt sınır ve muafiyet bayraklarıyla) olarak yapılandırılır. Ücretin **kimden kesileceği** (devreden, devralan veya paylaştırılmış) politika ile belirlenir.

### 8.3 Revizyon / Endeks Etkisi
* Hedef tutar artışı sonrası geçmiş kayıtlar değiştirilmez.
* Farkın vade uzatma, taksit artırımı veya çıkış/devir opsiyonlarıyla nasıl kapatılacağı politika setiyle yönetilir.

### 8.4 Temerrüt Eskalasyonu (`DEFAULT_ESCALATION`)
* **Teslimat öncesi gecikme:** Tolerans penceresi aşıldığında kota `DELINQUENT` olur; kura/erken teslimat uygunluğu askıya alınır ve likidite şelalesine gecikme sinyali düşer.
* **Teslimat sonrası temerrüt:** Teminatlı kotada eşik aşılırsa `COLLATERAL_DEFAULT` tetiklenir:
  1. İhtar / yeniden yapılandırma penceresi
  2. Teminat değerleme teyidi ve bloke sıkılaştırma
  3. Yasal/icra takibi (`ENFORCEMENT`) ve tasfiye/mahsup (`LIQUIDATED`)

---

## 9. Durum Makineleri (Özet)

* **Kota (`QuotaState`):** `PENDING` → `ACTIVE` ⇄ `DELINQUENT` → `ELIGIBLE` → `SCHEDULED` → `DELIVERED` (yan dallar: `RESCHEDULED`, `EARLY_EXIT_SETTLED`, `TRANSFERRED`, `COLLATERAL_DEFAULT`).
* **Tahsisat (`AllocationState`):** `DRAFT` → `FUNDABILITY_CHECKED` → `FUNDED_*` | `SLIPPED_RESCHEDULED` | `ON_HOLD` → `SETTLEMENT_PENDING` → `SETTLED` (telafi için `COMPENSATED`).
* **Köprü Dilimi (`BridgeTrancheState`):** `AVAILABLE` → `DRAWN` → `PARTIALLY_REPAID` → `REPAID` (veya `CAPPED_REJECTED` / `OVERDUE_ESCALATED`).
* **Teminat (`CollateralState`):** `NONE` → `PENDING_APPRAISAL` → `PLEDGED` → `RELEASED` (veya `DEFAULT_TRIGGERED` → `ENFORCEMENT` → `LIQUIDATED`).

---

## 10. Politika Motoru (`cel-go`) ve Protobuf Sınırı

* **Motor:** `cel.dev/cel-go/cel` doğrudan `internal/policy` içine gömülüdür. AST derlenir ve bellek içinde önbelleklenir.
* **Kaynak vs. Taşıma ayrımı:** CEL ifadelerinin kendisi `.proto` dosyalarına gömülmez; `policy` içinde metin ve versiyonlu kural kaydı olarak tutulur. Protobuf yalnızca yönetim ve değerlendirme taşıma sözleşmesini (`policy_key`, `version`, `expression`, `input_schema_version`, `checksum`, `EvalRequest`/`EvalResponse`, `reason_code`) içerir.
* **Güvenlik ve bağlam:** Sabit zaman/AST/bellek bütçesi, dış I/O ve rastgelelik yok. Bağlam: `pool`, `quota`, `liquidity`, `clock`. Her karar `eval_traces` içinde `policy_version` ve girdi özetiyle saklanır.

---

## 11. Mutabakat Toleransı, Demo Modu ve Güvenlik

* **Çekirdek mutabakat:** `SUM(debit) == SUM(credit)` ve para birimi bazlı defter kapanışında **tolerans sıfırdır (0)**.
* **İzinli sapma kapsamı:** Yalnızca dış adaptör/takas gecikmesindeki `SETTLEMENT_PENDING` kalemleri ve açıkça etiketlenmiş mikro `rounding_drift` farkları. Eşik aşımında kapanış durur, `reconciliation_drift` alarmı üretilir ve kayıt operatör incelemesine düşer.
* **Demo Runner:** Sanal saat üzerinden 24/60/120 aylık gruplar açar; düzenli ödeme, gecikme dalgası, erken çıkış ve revizyon olaylarını tetikler; her dönem sonunda invariant kontrolü çalıştırır. Simülasyon uçları konfigürasyon/derleme düzeyinde kapatılabilir ve ayrı veritabanında izole edilir.
* **API ve istemci:** Tek `.proto` kaynağından gRPC ve gRPC-Gateway üretilir; tüm mutasyonlarda `idempotency_key` zorunludur.
* **Güvenlik ve kurtarma:** mTLS (gRPC), OIDC/JWT (Gateway), RBAC, hassas alan şifreleme, imzalı politika anlık görüntüleri, PostgreSQL PITR ve transactional outbox replay.
