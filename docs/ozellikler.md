# Özellikler

OpenShift üzerindeki yapay zekâ platformunu tek adresten izleyen, salt okunur bir dashboard: LLM ve ML modelleri, batch işleri, GPU kapasitesi, kullanım ve LiteLLM gateway’i. Hiçbir sisteme yazmaz, veritabanı tutmaz; yalnızca kendi diskinde iki küçük dosya tutar ([Salt Okunur Çalışma](salt-okunur.md#salt-okunur-çalışma)).

Giriş OpenShift hesabıyla yapılır ve üç rol vardır: **viewer** ve **yönetici** (`managers`) yalnızca Yönetici görünümünü görür, aynı veriyi alır ve yalnızca menüde listelenen sayfalarda ayrışır; **editör** her şeyi görür, ekran oluşturur, yönetici sayfalarını düzenler ve üst bardaki **MLOps | Yönetici** anahtarıyla iki görünüm arasında geçer. Kimin hangi rolde olduğu OpenShift gruplarıyla, küçük bir YAML dosyasından yönetilir ([yetki dosyası](../SETUP.md#3-yetki-dosyası)): her rol için bir grup listesi ya da herkes için `*`.

| Görünüm | Kimin için | İçerik |
|---|---|---|
| **MLOps** | Platformu işleten ekip | Model, runtime, pod, ölçek planı ve batch ayrıntıları; LiteLLM anahtar, takım ve model erişimi. |
| **Yönetici** | Yöneticiler | Sade sayfalar: Özet, Kullanım, Kapasite, Envanter, Takımlar. Kubernetes terimi içermez. |
| **Ekranlar** | Editör kurar, herkes görür | Kart kataloğundan kurulan özel ekranlar: hazır, ortak (Git’ten) ve kişisel. Ayrıntı: [docs/ekranlar.md](ekranlar.md). |

Seçili sayfa, namespace ve filtre URL’de tutulur (`#/batch?ns=kredi-skor&f=critical`); filtreli görünüm link olarak paylaşılabilir.

## MLOps Görünümü

| Sayfa | Kaynak | Sınıflandırma |
|---|---|---|
| LLM modelleri | `LLMInferenceService`, `InferenceService` | Her `LLMInferenceService` LLM’dir. `InferenceService`, çalışan image’ı `LLM_RUNTIME_IMAGE_KEYWORDS` (ör. `vllm`) içeriyorsa LLM’dir. |
| ML modelleri | `InferenceService` | Image `ML_RUNTIME_IMAGE_KEYWORDS` (ör. `triton`) içeriyorsa ML’dir. İki listeye de uyan LLM sayılır. |
| Custom Serve | `InferenceService` | Image’ı iki listeye de uymayan tüm `InferenceService`’ler. |
| Batch modelleri | `CronWorkflow`, `Workflow`, pod | Cluster’daki tüm namespace’lerin CronWorkflow’ları, son çalışmaları ve pod’ları; her işin okuduğu ve yazdığı veritabanı tablosu (CronWorkflow spec’indeki ortam değişkenlerinden). |
| Projeler | Proje JSON’u, proje `values.yaml` | Her proje için namespace var mı, kaç CronWorkflow, InferenceService ve pod bulundu; ekibi, adı ve hangi ortamlarda kurulu olduğu. |
| Genel bakış | Hepsi | Sayılar, namespace dağılımı, sağlık durumu ve “dikkat gerektirenler”. |

**Model türü ve runtime.** Tür, modelin çalışan predictor pod’unun image’ından belirlenir (`kserve-container`); pod yoksa ServingRuntime’ın image’ından. Runtime adı `spec.predictor.model.runtime` alanından, o boşsa KServe’ün kendi seçtiğini yazdığı `status.servingRuntimeName` / `status.clusterServingRuntimeName` alanından okunur (KServe 0.15 ve sonrası). InferenceService’in istediği ServingRuntime namespace’te yoksa model yine doğru sayfada kalır; satırında “InferenceService’in istediği runtime yok” uyarısı, ayrıntısında namespace’teki mevcut runtime adları ve KServe’ün kendi hata mesajı görünür.

**Pod ve replika.** `InferenceService` pod’ları `serving.kserve.io/inferenceservice`, `LLMInferenceService` pod’ları `app.kubernetes.io/name` ve `app.kubernetes.io/part-of=llminferenceservice` etiketleriyle bağlanır. Replika olarak yalnızca predictor (iş yükü) pod’ları sayılır; transformer ve explainer pod’ları listede görünür ama sayılmaz.

**Ölçek planına uyum (KEDA + Thanos).** Zaman bazlı ölçeklenen modeller için son 7 günün özeti: planına uyan model sayısı, ölçek artışı gecikmesi, hedefe ulaşılamayan artışlar, eksik ve fazla GPU-saat. Model ayrıntısında hedef ile sağlıklı replikayı üst üste çizen grafik ve olay tablosu vardır. ScaledObject’in durumu (hazır değil, fallback, duraklatılmış) model sorunu olarak gösterilir. Kurallar için bkz. [Durum kuralları](#durum-kuralları).

**Motor metrikleri (vLLM).** `THANOS_URL` açıksa LLM sayfasındaki her modelin satırında anlık yükü (istek/sn, işlenen istek) ve varsa uyarısı (kuyruk, dolu KV cache, yüksek hata oranı) görünür. Model ayrıntısında vLLM’in kendi metrikleri vardır: işlenen ve kuyruktaki istek, istek ve token hızı, ilk token süresi, token arası süre, yanıt süresi, kuyrukta bekleme (p95’ler), KV cache doluluğu, önbellek isabeti, kesilen istekler ve hata oranı. Aynı veriler “Dil modeli motorları” kartıyla özel ekranlara konabilir.

**Batch işlerinin tabloları.** Bir işin girdi ve çıktı tablosu CronWorkflow’un kendi spec’inden okunur: `spec.workflowSpec.templates` içinde işi çalıştıran container’ın (`container`, `script` ya da `containerSet`; init container ve sidecar değil) ortam değişkenleri. Yalnızca şu on ad okunur ve yalnızca düz `value:` değerleri (`valueFrom` okunmaz):

| Değişken | Gösterilen |
|---|---|
| `INPUT_SERVER`, `INPUT_DATABASE`, `INPUT_SCHEMA`, `INPUT_TABLE` | Girdi tablosu: sunucu, veritabanı, şema, tablo |
| `OUTPUT_SERVER`, `OUTPUT_DATABASE`, `OUTPUT_SCHEMA`, `OUTPUT_TABLE` | Çıktı tablosu |
| `EXPERIMENT_ID`, `LIMIT` | İşin deney kimliği ve satır sınırı (yalnızca editöre) |

Gösterilen tablo, CronWorkflow spec’inin bildirdiğidir; spec bu konuda kesin değilse hiçbir tablo gösterilmez ve iş “tablosu belirsiz” olarak işaretlenir (`tablesUnclear`, editöre ve viewer’a gider). Spec, `entrypoint`’ten başlayarak adımların (`steps`) ve DAG görevlerinin çağırdığı template’ler üzerinden izlenir; yalnızca bu yolla ulaşılan template’lerin container’ları (`container`, `script`, `containerSet`, satır içi template’ler) okunur. Ulaşılmayan artık bir template ne gösterilir ne de sonucu belirsiz yapar. Kesin sayılması için: `entrypoint` olmalı ve bir template’e çıkmalı; iki template aynı adı taşımamalı; yol spec dışına çıkan bir başvuruya (`templateRef`, `workflowTemplateRef`) varmamalı, çünkü orada çalışanın ne olduğu bu nesnede yazmaz; ulaşılan container’lardan tam olarak biri `INPUT_*`/`OUTPUT_*` değişkeni (düz değer ya da `valueFrom`) taşımalı; işin yanında çalışanlar (iş akışının ya da bir adımın veya görevin `onExit`’i ve her `hooks` kaydı) spec dışına çıkmamalı ve ulaştıkları hiçbir container bu değişkenleri taşımamalı (bu değişkenleri taşımayan, ör. e-posta gönderen bir çıkış işleyicisi sorun değildir); `templateDefaults` bu değişkenleri taşımamalı; ve uygulanan hiçbir `podSpecPatch` (spec’in, `templateDefaults`’un ya da ulaşılan bir template’in) çözümlendiğinde herhangi bir container’a `env` ya da `envFrom` vermemeli, `{{` içermemeli ve çözümlenebilmeli (YAML ya da JSON). Yalnızca `priorityClassName`, `nodeSelector`, `tolerations` ya da `resources` değiştiren bir yama sorun değildir. `{{inputs.parameters.tablo}}` gibi bir Argo ifadesi, işin çalışırken aldığı değer olmadığı için gösterilmez; her değer alanının biçiminde olmalıdır, değilse (bağlantı dizesi, anahtar taşıyan bir adres, `Pass = x` gibi; kimlik bilgisi olabilir) ne gösterilir ne de önbellekte tutulur: sunucu bir ana makine adıdır, isteğe bağlı SQL Server örneği ve portuyla (`SQLPROD01\ANALIZ,1433`, `sqldw02.ic.example:1433`); veritabanı, şema ve tablo harf (Türkçe dahil), rakam, boşluk ve `_ $ # . [ ] -` karakterlerinden oluşur, en çok 128 karakter, `=` ve `;` içermez; `EXPERIMENT_ID` harf, rakam ve `. _ -` (en çok 64); `LIMIT` yalnızca rakam (en çok 12); görünmeyen ya da Latin olmayan karakter içeren, satır sonu taşıyan ya da 253 bayttan uzun değer de gösterilmez. Aynı ad iki kez yazılmışsa container’ın aldığı sonuncusu geçerlidir.

Cluster önbelleğine bir CronWorkflow’dan yalnızca okunanlar girer: `schedule`, `schedules`, `timezone`, `suspend`, `entrypoint`; her template’in adı, container’larının (init container ve sidecar dahil) `image` alanı ve işi çalıştıran container’ların bu on değişkeni (düz değeri, alanının biçiminde değilse boş değeri, ya da yalnızca `valueFrom` olduğu); her adımın ve DAG görevinin çağırdığı template’in adı ve satır içi template’i; iş akışının, adımların ve görevlerin `onExit` template adı ve `hooks` kayıtlarının çağırdığı template’in adı; `templateRef` ve `workflowTemplateRef` için yalnızca spec dışına çıkan bir başvuru olduğuna dair bir işaret; `templateDefaults`’tan aynıları; `podSpecPatch`’ten yalnızca tabloları değiştirebileceğine dair bir işaret; durumdan `lastScheduledTime` ve `active`; annotation’lardan yalnızca okunanlar (bkz. [Performans](#performans)). Diğer her şey (diğer ortam değişkenleri, parametre değerleri, komut satırları, betik kaynakları, HTTP başlıkları, kaynak manifestleri, `podSpecPatch` metni) belleğe alınmadan atılır: orada parola olabilir. Liste tablo adıyla da aranabilir. Viewer’a tablo adı gider, sunucu adı gitmez.

**Ekip ve ortamlar (values.yaml).** `AZURE_VALUES_REPO_URL_TEMPLATE` verilirse her projenin kendi deposundaki `values.yaml` (`AZURE_VALUES_PATH`, ör. `Projects/MainProject/values.yaml`) okunur: `project.team`, `project.name`, `project.description` ve `project.batchDeploys` kayıtlarının her biri (`imageId`, `experimentId`, `runId`, `limit`, `enabled`, `cronExpression`, `inputDB`, `outputDB`). Dosya her ortamın dalında okunur: bu cluster’ın ortamı `AZURE_VALUES_BRANCH` (ör. `UAT`), diğerleri `AZURE_VALUES_OTHER_BRANCHES` (ör. `PROD,PROD2`). Projeler sayfası her proje için ortamları gösterir: dosya okundu, o dalda proje ya da dosya yok (hata sayılmaz: proje o ortamda kurulu değildir), okunamadı, henüz okunmadı; ve her ortamdaki kayıt sayısı. Ekip, bu cluster’ın ortamındaki dosyadan alınır ve projenin modellerinde ve işlerinde de gösterilir. Kullanıcı listeleri, e-postalar ve diğer alanlar okunmaz. Kayıtların ayrıntısı ve açıklama yalnızca editörlere gönderilir; viewer ortam adını, durumunu ve kayıt sayısını görür.

Bu cluster’ın ortamındaki kayıtların `imageId` değeri ayrıca Nexus’ta kontrol edilir ve sonucu kaydın yanında gösterilir. Böylece dosyada yeni bir imaj kimliği yazılmış ama imaj Nexus’a gönderilmemişse dağıtımdan önce görülür. Bu kontrol işlerin kendi imajlarından ayrı tutulur: işin image rozetini, “Image Nexus’ta yok” sayacını, yönetici ekranlarındaki sayıları ve Nexus kaynağının durumunu etkilemez.

`values.yaml` proje ekibinin yazdığı bir dosyadır ve yabancı bir girdi gibi okunur: en çok 256 KiB, tek belge; `&`/`*` (anchor ve alias), etiketli anahtar ya da birleştirme anahtarı (`<<`) içeren dosya okunmaz; anahtarlar büyük/küçük harfine kadar aynen eşleşir; `project` ya da `batchDeploys` beklenen biçimde değilse (ör. liste yerine nesne) dosya okunmaz. Ekranda görünen, chart’ın gerçekten aldığı değer olmalıdır: dosya hem yazıldığı gibi hem de chart’ın okuduğu gibi (Helm’in YAML okuyucusuyla) okunur ve `batchDeploys` içindeki bir değerde ikisi ayrışıyorsa dosya reddedilir. Bu, tırnaksız yazılmış ve YAML’ın sayı ya da evet/hayır saydığı değerlerde olur (`017`, `0x1F`, `1e3`, `yes`, `on`, Helm’in `1.2345678e+07` diye yazdığı büyük sayılar); çözüm değeri tırnak içinde yazmaktır. `enabled` yalnızca gerçek bir evet/hayır değeriyse gösterilir (tırnaklı `"false"` metindir). Değerlerde yalnızca görünen karakterler kabul edilir (ASCII ve Türkçe dahil Latin harfleri). `batchDeploys` içinde gösterilemeyen bir değer (başka karakter, satır sonu, baştaki ya da sondaki boşluk, 253 bayttan uzun, liste ya da nesne) bulunan ya da 200’den fazla kayıt taşıyan dosya reddedilir: hiçbir kayıt sessizce eksik gösterilmez. Ekip, ad ve açıklama için ise gösterilemeyen değer dosyayı reddettirmez, boş bırakılır. Okunamayan bir dosyanın son okunan hâli en çok 24 saat, “şu an okunamıyor” notuyla gösterilir.

**Filtreleme.** Her grafikteki çubuk, segment ve KPI kartı tıklanınca o sayfanın listesini filtreler. Aktif filtreler listenin üstünde kaldırılabilir etiketler olarak görünür.

## Yönetici Görünümü

| Sayfa | Soru | İçerik |
|---|---|---|
| Özet | Nasıl gidiyoruz? | Seçilen dönemin özeti ve öne çıkanlar; envanter özeti ve takımlar. |
| Kullanım | Ne kadar kullanılıyor, ne kadara? | LLM ve Batch kullanımının seyri ve model başına dağılımı; LiteLLM harcaması. |
| Kapasite | GPU yetiyor mu? | GPU profilleri, dönem içindeki GPU seyri, projelere göre GPU. |
| Envanter | Neler çalışıyor? | Tüm modeller ve zamanlanmış işler, filtreleriyle: türü, takımı, durumu ve ortamı. |
| Takımlar | Hangi takımın nesi var? | Takım başına proje ve model sayıları, türlerine göre. |

**Sayfaları düzenleme ve kim görür.** Editör bir yönetici sayfasında **Bu sayfayı düzenle** ile kartları ekler, çıkarır, sıralar ve genişliklerini değiştirir; **Kim görebilir** ile sayfanın Yönetici (`managers`) ve İzleyici (`viewers`) rollerinden hangisinin menüsünde listeleneceğini seçer (editörler her sayfayı görür); **Kaydet** ile herkes için geçerli olur, **Varsayılana dön** sayfayı uygulamayla gelen hâline döndürür. Değişiklikler uygulamanın kendi diskinde, `report.json`’ın yanındaki `pages.json` dosyasında tutulur (`REPORT_DATA_DIR`; yoksa düzenleme kapalıdır ve sayfalar hazır hâliyle görünür). Kaydedilmiş bir sayfa, ortak dosyadaki aynı sayfanın yerine geçen ekrandan (`replaces`) önce gelir.

### Kim Hangi Ekranı Görür

Üç rol vardır; bir kullanıcı girdiği listelerin en yükseğindeki rolü alır (`editors` > `managers` > `viewers`, [yetki dosyası](../SETUP.md#3-yetki-dosyası)).

| Ekran | Editör (`editors`) | Yönetici (`managers`) | İzleyici (`viewers`) |
|---|---|---|---|
| MLOps görünümü (Genel bakış, modeller, batch işleri, projeler, LiteLLM sayfaları) | Görür | Görmez | Görmez |
| Yönetici · Özet | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Kullanım | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Kapasite | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Envanter | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Takımlar | Görür | Varsayılan: görür | Varsayılan: görür |
| Ortak ekranlar (ekran dosyası) | Görür | Ekranın `groups` listesindeki gruptaysa | Ekranın `groups` listesindeki gruptaysa |
| Yayındaki ekranlar ([Ekran Yayınlama](#ekran-yayınlama)) | Görür | “Yönetici” işaretliyse ya da ekranın gruplarından birindeyse | “İzleyici” işaretliyse ya da ekranın gruplarından birindeyse |
| Paylaşılan sayfa ([Paylaşım Bağlantısı](paylasim.md#paylaşım-bağlantısı-ve-power-bi), `SHARE_LINKS=on`) | Paylaşım bağlantısını bilen herkes görür: girişsiz, rolsüz, uygulamanın kullanıcısı olmayanlar da | Paylaşım bağlantısını bilen herkes | Paylaşım bağlantısını bilen herkes |
| Yönetici sayfasını düzenleme, “Kim görebilir” ayarı, ekran yayınlama, paylaşım bağlantısı oluşturma ve iptal etme | Yapar | Yapamaz | Yapamaz |

- **Editör her ekranı görür.** “Kim görebilir” ayarı editörü kapsamaz; bir sayfayı editörden gizlemenin yolu yoktur.
- **“Varsayılan: görür”**, editörün bir sayfayı düzenlerken “Kim görebilir” kutularından Yönetici ya da İzleyici’yi kaldırmadığı sürece geçerlidir. Kaldırılırsa sayfa o rolün menüsünden çıkar; adresi doğrudan açan, kendi ilk sayfasına yönlendirilir. Bir rolün hiç sayfası kalmazsa o roldekiler “Size açılmış bir yönetici sayfası yok. Erişim için MLOps ekibine başvurun.” uyarısını görür.
- **MLOps görünümü ayarlanamaz:** yalnızca editörlere açıktır. İçindeki ayrıntılar (anahtarlar, iç adresler, ham hata metinleri, LiteLLM anahtar ve kullanıcıları) sunucuda editör olmayanlara hiç gönderilmez.
- **Görünürlük bir veri sınırı değildir.** Yönetici ve izleyici aynı yönetici verisini alır (sunucu ikisine de aynı kısmı gönderir); “Kim görebilir” yalnızca menüyü ve sayfa yönlendirmesini belirler. Bir rolden saklanması gereken bir veri varsa onu editöre özel bırakmak gerekir, sayfayı gizlemek yetmez.

**Sayfa görünürlüğü bir veri sınırı değildir.** Sunucu `GET /api/pages` yanıtında yönetici ve izleyiciye yalnızca kendi rolüne açık sayfaları gönderir, ama bütün yönetici sayfaları aynı veri uçlarını (`/api/dashboard`, `/api/insight`, `/api/report`) kullanır ve bu uçlar yönetici ile izleyiciye aynı veriyi verir. Bir sayfayı bir rolden gizlemek menüyü sadeleştirir; o sayfanın gösterdiği rakamları o rolden saklamaz. Bir rolün görmemesi gereken veri varsa o kişiler uygulamaya hiç alınmamalıdır.

### Ekran Yayınlama

Bir editör kendi tarayıcısında kurduğu kişisel ekranı Azure Repos’a PR açmadan doğrudan yayınlayabilir:

1. Kişisel ekranda **Yayınla**’ya basın.
2. “Kim görebilir” penceresinde **Yönetici** ve/veya **İzleyici** kutusunu işaretleyin, gerekirse **OpenShift grupları** alanına grup adlarını virgülle ayırarak yazın. Boş bırakılırsa ekranı yalnızca editörler görür.
3. Ekran sunucuya kaydedilir, tarayıcıdaki kişisel kopya kaldırılır ve menüde **Yayında** etiketiyle görünür. Editör onu **Düzenle** ile değiştirir (Kaydet yeniden yayınlar) ya da **Yayından kaldır** ile siler.

Kim görür: editörler her yayındaki ekranı görür. Yönetici ya da izleyici bir ekranı, ekran **Yönetici görünümünde** ise ve rolü işaretliyse ya da OpenShift gruplarından biri ekranın grupları arasındaysa görür. MLOps görünümündeki bir ekran yalnızca editörlere yayınlanır. Sunucu `GET /api/pages` yanıtında her kullanıcıya yalnızca görebildiği ekranları gönderir; yönetici ve izleyici rol ve grup listesini hiç almaz.

Bilinmesi gereken iki sınır:

- `system:` ile başlayan OpenShift grupları (ör. `system:authenticated`) oturum açan herkesi kapsadığı için kabul edilmez; herkese açmak için **Yönetici** ve **İzleyici** kutuları kullanılır.
- Yayındaki bir ekran, ortak dosyada tanımlı bir özel metriği kullanabilir. Bu metriğin değeri, ekranı görebilen herkese gider; ortak dosyada o metriği yalnızca belli grupların ekranında kullanmak, onu bu gruplarla sınırlamaz. Yayınlama yetkisi editörlerde olduğundan bu bilinçli bir kabuldür; bir metrik gerçekten belli bir grupla sınırlı kalmalıysa yayındaki ekranlarda kullanılmamalıdır.

Yayındaki ekranlar uygulamanın kendi diskinde, `REPORT_DATA_DIR/pages.json` içinde saklanır (en çok 50 ekran); `REPORT_DATA_DIR` yoksa yayınlama kapalıdır. Azure Repos’taki ortak ekran dosyası aynen çalışmaya devam eder; yayındaki bir ekran onun bir ekranıyla aynı kimliği alamaz. Ekran yalnızca kart kimlikleri ve düz ayarlar taşır: özel metrikler ve PromQL sorguları yine **yalnızca** ortak ekran dosyasından gelir. Yayındaki bir ekranın metrik kartı ancak o dosyada tanımlı bir metriği gösterebilir ve o metriğin sonucu yalnızca ekranı görebilenlere gönderilir.

`MANAGER_SHOW_PROBLEMS=off` ise Yönetici görünümü sorun listesi, sorun sayısı ve sorun rozeti göstermez; MLOps görünümü değişmez.

Küme verisiyle çalışan kartlar her zaman açıktır. GPU kapasitesi, kullanım oranı, kullanım ve erişilebilirlik kartları Thanos’tan beslenir (`THANOS_URL`); Thanos kapalıysa ya da bir metrik cluster’da yoksa o kart gizlenir veya nedenini yazar, sayfa bozulmaz. Okunan metriklerin listesi [docs/ekranlar.md](ekranlar.md#thanostan-okunan-metrikler) içindedir.

Yönetici verisi sistemi yormaz: sunucu sabit bir sorgu listesini kendi zamanlamasıyla çalıştırır (anlık değerler dakikada bir, 7 günlük eğriler beş dakikada bir) ve sayfa isteklerini bellekten yanıtlar.

**Batch metrikleri.** Batch işlerinin kendi yayımladığı metrikler, iş başına (`model_name` etiketi, değeri namespace adıdır) okunur: `mlops_batch_input_max_id` (girdideki en büyük kimlik), `mlops_batch_current_offset` (işlenen konum), `mlops_batch_current_processed` (bu çalışmada işlenen), `mlops_batch_total_predicted_rows` (bu çalışmada tahmin edilen satır), `mlops_batch_cumulative_predicted_rows_total` (toplam tahmin edilen satır) ve `mlops_batch_job_status` (0 başarısız, 1 başarılı). Durum `min by (model_name) (...)`, diğerleri `max by (model_name) (...)` ile sorulur: aynı iş için “başarılı” diyen ikinci bir seri, gerçek bir başarısızlığı gizleyemez. Etiketi geçerli bir namespace adı olmayan satır atılır. `BATCH_METRICS_NAMESPACE` verilirse yalnızca o namespace’te (platformun batch metrik exporter’ı) toplanan seriler okunur; boşsa metrik yayımlayabilen her iş yükü başka bir namespace’in işi için rakam yazabilir.

**GPU profilleri.** Kapasite sayfası GPU’yu profil başına gösterir: tam GPU (`GPU_RESOURCE_NAME`, ekranda `GPU_FULL_NAME` adıyla, ör. `GH200`) ve her MIG dilimi (`1g.20gb` gibi). Kapasite `kube_node_status_allocatable`, ayrılan `kube_pod_container_resource_requests` metriğinden (yalnızca çalışan pod’lar) okunur; her profil için namespace başına ayrılan miktar da listelenir. `GPU_SHOWN_PROFILES` verilirse yalnızca o MIG profilleri gösterilir; boşsa hepsi.

## Özel Ekranlar

Kullanıcı, kart kataloğundan kendi ekranını kurar: hangi veriler görünecek, hangi sırada, hangi namespace’ler için. Ekranlar üç türdür: uygulamayla gelen **Hazır**, Azure Repos’taki bir JSON dosyasından herkese gelen **Ortak** ve tarayıcıda saklanan **Kişisel**. Yönetici görünümünün hazır sayfalarını (Özet, Kullanım, Kapasite, Envanter, Takımlar; `exec`, `exec-usage`, `exec-capacity`, `exec-inventory`, `exec-teams`) editör doğrudan uygulamada düzenler ([Yönetici Görünümü](#yönetici-görünümü)); ortak dosyada bir sayfanın yerine geçen ekran (`replaces`) da çalışmaya devam eder, ama uygulamada kaydedilmiş sayfa ondan önce gelir. Ortak bir ekran `groups` alanıyla OpenShift gruplarına sınırlanabilir: o ekranı yalnızca bu grupların üyeleri ve editörler alır; viewer grup listesini hiçbir zaman görmez. Katalogda olmayan bir veri, ortak dosyada PromQL ile **özel metrik** olarak tanımlanır; görünümü `kpi`, `table`, `trend` ya da `bar` (yatay çubuklar) olabilir. Katalog, dosya biçimi ve güvenlik sınırları: [docs/ekranlar.md](ekranlar.md).

## LiteLLM

LiteLLM proxy’sini master key ile **salt okunur** gösterir: sunucu LiteLLM’e yalnızca sabit bir listedeki `GET` uç noktalarını çağırır (`/key/list`, `/v2/team/list`, `/user/list`, `/model/info`, `/tag/list`, `/v1/access_group`).

Tarayıcıya yalnızca arayüzün okuduğu alanlar gider (sunucudaki izin listesi: `internal/litellm/handler.go`). Master key, anahtarların hash’i ve son karakterleri, `metadata` ve `config` içindeki callback ayarları, deployment’ların `api_base` ve `api_key` değerleri sunucudan çıkmaz. Hata mesajlarında LiteLLM’in yanıt metni yer almaz.

| Sayfa | Ne gösterir | Filtreler |
|---|---|---|
| Özet | Model, etiket ve takım başına anahtar sayısı | — |
| Anahtarlar | Etkin model erişimi, etiketler, takım, durum | model erişimi, erişim kapsamı, etiket, takım, kullanıcı, durum |
| Modeller | Deployment’lar ve erişen anahtar sayısı | anahtarın erişimi, erişim grubu, etiket, sağlayıcı, mod, erişen takım |
| Etiketler | Anahtar, takım ve model etiketleri | kullanıldığı yer |
| Takımlar, Kullanıcılar | Model erişimi, etiketler, anahtar ve üye sayıları | model erişimi, erişim kapsamı, etiket, takım, rol, durum |

**Etkin model erişimi** LiteLLM’in istek anındaki kuralıyla hesaplanır: anahtarın kendi model listesi, takımının listesiyle (takımı yoksa sahibi kullanıcınınkiyle) kesiştirilir. Boş liste kısıtlama yok demektir; `*` ve `all-proxy-models` tüm modeller, erişim grubu adı o grubun modelleri, `all-team-models` takımdan miras demektir. Kullanıcıda `no-default-models` varsa kişisel anahtarları hiçbir modeli kullanamaz. Kısıtlı bir anahtar ya da takım, unified access group’larındaki modelleri de kullanır. `openai/*` gibi bir joker modelin adına uygulanır.

Modellerdeki **etiketler**, LiteLLM’in yönlendirmede kullandığı `litellm_params.tags` alanıdır. Kendi etiketi olmayan modelde, LiteLLM’in Tag ekranında o modele atanmış etiketler gösterilir. **Erişen takım**, takımın model erişiminden hesaplanır.

Veri, bir LiteLLM sayfası açıldığında ve “Yenile”ye basıldığında istenir. Sunucu LiteLLM’i en çok 30 saniyede bir okur ve aynı anda gelen istekler tek okumayı paylaşır; bu yüzden master key ile yapılan çağrı sayısı kullanıcı sayısıyla artmaz. Harcama kayıtları (`/spend/logs`) bilerek gösterilmez.

## Performans

- Kubernetes verisi informer cache’inden okunur; tarayıcı isteği hiçbir zaman Kubernetes, Azure, Nexus, Thanos ya da LiteLLM’i beklemez (LiteLLM’in 30 saniyede bir yenilenen okuması hariç).
- Kaynaklar cluster genelinde kaynak başına tek watch ile izlenir. Yalnızca pod’lar, model ya da CronWorkflow bulunan namespace’lerde ayrı ayrı izlenir.
- Cache’e yalnızca okunan alanlar girer: her nesnenin annotation’larından yalnızca okunanlar kalır (`workflows.argoproj.io/scheduled-time`, `autoscaling.keda.sh/paused`, `autoscaling.keda.sh/paused-replicas`; `last-applied-configuration` dahil diğerleri atılır); pod’lardan container ortam değişkenleri, komut satırları ve volume’lar; Workflow’lardan şablonlar ve node ağacı atılır; CronWorkflow’lar yalnızca zamanlama, template adları, image’lar ve batch tablolarının on değişkeniyle yeniden kurulur ([ayrıntı](#mlops-görünümü)).
- `/api/dashboard` yanıtı 2 saniye boyunca paylaşılır; hesaplama maliyeti kullanıcı sayısıyla artmaz.
- Nexus kontrolleri arka planda yapılır, `IMAGE_CACHE_TTL` boyunca cache’lenir, eşzamanlılık `REGISTRY_CHECK_CONCURRENCY` ile sınırlanır.
- API yanıtı gzip ile, hash’li JS/CSS dosyaları önceden sıkıştırılmış olarak ve `immutable` cache başlığıyla sunulur.
- Arayüz `UI_REFRESH_INTERVAL` aralığıyla yenilenir, sekme gizliyken yenilemeyi durdurur. Grafikler bağımlılıksız SVG/CSS bileşenleridir.

## Durum Kuralları

- **Model durumu** kaynağın `Ready` condition’ından gelir: `True` → Hazır, `False` → Hazır değil (reason/message gösterilir), condition yoksa Bilinmiyor.
- **Ayrılan GPU** = replika başına GPU limiti (yoksa request) × şu an GPU tutan replika sayısı (bir node’a yerleşmiş, `Running` ya da `Pending` predictor pod’ları). Pod bilgisi yoksa `minReplicas` (belirtilmemişse 1) kullanılır. MIG dilimleri profil bazında ayrı sayılır.
- **Zaman bazlı ölçekleme (KEDA):** Modelin iş yükünü (`<model>-predictor`, `<model>-kserve` ya da modelin adı) hedefleyen ScaledObject modele bağlanır. Her saatin hedef replikası, o saatte aktif cron tetikleyicilerinin en büyük `desiredReplicas` değeridir; hiçbiri aktif değilse `minReplicaCount` geçerlidir ve sonuç `maxReplicaCount` ile sınırlanır. Bir pencere, KEDA’daki gibi sonraki bitişi sonraki başlangıcından önce geliyorsa aktiftir. Sağlıklı replika, tüm container’ları hazır olan `Running` predictor pod sayısıdır. Hedef değiştikten sonraki 10 dakika ölçek artışı sayılır, sorun sayılmaz.
- **Plan ve gerçek (Thanos):** Hedef replika `kube_deployment_spec_replicas`, sağlıklı replika `kube_deployment_status_replicas_available` metriğinden 1 dakika çözünürlükle okunur. Açılışta son 7 gün günlük parçalar hâlinde, sonra dakikada bir yalnızca son dakikalar okunur; bir parça başarısız olursa öncekiler korunur. Aynı yöndeki ardışık hedef değişiklikleri (ör. KEDA’nın 0→1→N adımı) tek ölçek olayıdır; gecikme, sağlıklı replikanın son hedefe ulaştığı ana kadar geçen süredir. Thanos’un “hâlâ hedefin altında” dediği bir olay, canlı pod’lar hedefi karşılıyorsa gösterilmez. Yalnızca Deployment hedefleyen ScaledObject’lerin geçmişi vardır; başka türde hedef (ör. LeaderWorkerSet) arayüzde belirtilir.
- **Batch:** Bir CronWorkflow’un en yeni 50 çalışması okunur; daha eskiler geçmişte görünmez. En çok 20 zamanlama okunur. Gösterilemeyen bir zamanlama ya da timezone (görünmeyen karakter, zamanlamada 100, timezone’da 64 bayttan uzun) iletilmez, satırda neden yazar. CronWorkflow’un son çalışması `workflows.argoproj.io/scheduled-time` annotation’ına, yoksa oluşturulma zamanına göre seçilir. Sonraki çalışma CronWorkflow timezone’uyla hesaplanır; timezone yoksa UTC varsayılır ve uyarı gösterilir. Okunamayan bir zamanlama yalnızca kendi satırında hata olarak görünür.
- **Kaynak durumları** (küme, pod’lar, proje listesi, Nexus, Thanos) ve son başarılı güncellenme zamanları sol menünün altında gösterilir.
