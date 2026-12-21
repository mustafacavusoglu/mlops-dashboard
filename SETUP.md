# Kurulum

MLOps Monitor’ün OpenShift’e kurulumu. Ürünün ne yaptığı [README](README.md)’de, özelliklerin ayrıntısı [docs/](docs/ozellikler.md) altındadır.

**Kurulum yapacaksanız** (ya da bir yapay zekâ asistanına yaptıracaksanız) aşağıdaki özetten sonra [Canlıya Alma Rehberi](#canlıya-alma-rehberi) bölümünü yukarıdan aşağıya izleyin: adımlar, komutlar ve beklenen sonuçlar sırayla oradadır.

## Kurulum Özeti

1. Kurulum yolunu seçin: tek ortam için [tek dosya](#tek-dosyayla-kurulum), birden çok ortam ya da farklı namespace/ad için [parametreli Template](#parametreli-kurulum).
2. Kurulumu bir asistan yapıyorsa önce [Asistan İçin Kurallar](#asistan-i̇çin-kurallar)’ı ona verin.
3. Cluster-admin olduğunuzu doğrulayın ve adresleri, grupları, anahtarları toplayın: [Adım 1](#adım-1-ön-koşullar-ve-toplanacak-bilgiler).
4. İmajı kurum içi registry’ye kopyalayın ve digest’i [Sürümler](#sürümler) tablosuyla karşılaştırın: [Adım 2](#adım-2-i̇majı-kurum-i̇çi-registryye-alma).
5. `deploy/install.example.yaml`’ı `deploy/install.prod.yaml` olarak kopyalayıp `DEĞİŞTİR` satırlarını doldurun: [Adım 3](#adım-3-kurulum-dosyasını-doldurma).
6. Mevcut kurulumu yedekleyin ve `oc apply --dry-run=server` ile deneyin: [Adım 4](#adım-4-yedek-ve-kuru-çalıştırma).
7. `oc apply` ile kurun; pod `2/2 Running` olmalı ve üç rol girişte doğru ekranı görmeli: [Adım 5](#adım-5-uygulama-ve-doğrulama).
8. Sol menüdeki kaynak durumlarının “Hazır” olduğunu ve özellikleri kontrol edin: [Adım 6](#adım-6-kurulum-sonrası-kontroller).
9. İsteğe bağlı: zamanlanmış e-posta raporlarını açın: [Adım 7](#adım-7-e-posta-raporlarını-açma-i̇steğe-bağlı).
10. İsteğe bağlı: başka OpenShift kümelerini ortam olarak ekleyin: [Adım 8](#adım-8-ortam-ekleme-i̇steğe-bağlı).
11. Sorun çıkarsa [Sorun Giderme](#7-sorun-giderme) tablosuna bakın; `0.0.37`’den geçiyorsanız [Eski Sürümden Geçiş](#eski-sürümden-0037-geçiş)’i okuyun.
12. Sonraki sürümler ve kaldırma: [Güncelleme Ve Kaldırma](#güncelleme-ve-kaldırma). Bütün ayar anahtarları: [Konfigürasyon](#konfigürasyon).

## Canlıya Alma Rehberi

Bu bölüm kurulumun baştan sona sırasıdır. Bir kişi ya da bir yapay zekâ asistanı (ör. GitHub Copilot) yukarıdan aşağıya izleyerek kurulumu tamamlayabilir: her adımda çalıştırılacak komut, beklenen sonuç ve sonuç farklıysa bakılacak yer yazar. Ayrıntılar [OpenShift Kurulumu](#openshift-kurulumu) bölümündedir.

### Asistan İçin Kurallar

Kurulumu bir asistan yapıyorsa şu kurallara uyar:

- Yalnızca `deploy/*.prod.*` adlı kopyaları düzenle. `deploy/install.example.yaml` üretilen bir dosyadır, `deploy/openshift.yaml` Template’tir; ortam değerleri bu ikisine yazılmaz.
- `deploy/*.prod.*` dosyaları sır içerir: commit etme, içeriğini sohbete ya da log’a yazma. Token ve anahtarları kullanıcıdan iste; değer uydurma.
- “DEĞİŞTİR” işaretli bir satırın değerini bilmiyorsan kullanıcıya sor. Örnek değerleri (`ORG`, `CLUSTER.DOMAIN`, `/path/to/...`, `example.com`) yerinde bırakma.
- Komutları sırayla çalıştır. Her adımın “Beklenen” sonucunu gör; farklıysa [Sorun Giderme](#7-sorun-giderme) tablosuna bak, tahminle ilerleme.
- Bir sorunu çözmek için güvenlik ayarlarını gevşetme: TLS doğrulamasını kapatma, yetki ConfigMap’ini kaldırma, kullanıcıya sormadan `viewers` ya da `editors` listesine `*` yazma, ClusterRole’e izin ekleme, `securityContext` alanlarını değiştirme, NetworkPolicy’yi kalıcı olarak silme.
- Kurulum yalnızca hedef namespace’e (`mlops-apps`) ve üç cluster kapsamlı nesneye (bir ClusterRole, iki ClusterRoleBinding) dokunur. Başka bir namespace’te hiçbir şey değiştirme.
- Uygulama salt okunurdur. Bu rehberdeki hiçbir adım modellere, CronWorkflow’lara, LiteLLM’e ya da Azure depolarına yazmaz (tek istisna: Adım 6’da ekran dosyasının depoya eklenmesi; onu kullanıcı yapar).

### Adım 1: Ön Koşullar Ve Toplanacak Bilgiler

```sh
oc whoami                                        # doğru cluster ve kullanıcı
oc auth can-i create clusterrolebinding          # "yes" beklenir (cluster-admin)
```

| Değer | Nasıl bulunur | Dosyadaki satır |
|---|---|---|
| Console adresi | `oc whoami --show-console` | `OPENSHIFT_CONSOLE_URL` |
| Grup adları | `oc get groups` | `viewers`, `managers` (isteğe bağlı), `editors` |
| Proje listesinin deposu, dalı ve dosya yolu | Azure Repos; dal `main` değilse `AZURE_REPO_BRANCH` de değişir | `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` |
| Azure PAT | “Code (Read)” kapsamı yeterlidir. Proje listesinin deposunu ve, batch tabloları isteniyorsa, proje depolarını okuyabilmelidir. | `AZURE_TOKEN` |
| Proje depolarının ad kalıbı | Depo adı namespace ile aynıysa `…/_git/{namespace}`, proje anahtarıyla aynıysa `…/_git/{project}`; önek ya da sonek olabilir (`…/_git/app-{namespace}`). Kurum içi Azure DevOps Server’da kalıp `https://git.example.com/DefaultCollection/PROJECT/_git/{namespace}` biçimindedir. Sunucu `AZURE_REPO_URL` ile aynı olmalıdır. `values.yaml` başka bir yoldaysa `AZURE_VALUES_PATH` de değişir. İstenmiyorsa boş bırakılır. | `AZURE_VALUES_REPO_URL_TEMPLATE`, `AZURE_VALUES_PATH` |
| Ortamların dalları | Proje depolarında bu cluster’ın ortamının dalı (ör. `UAT`) ve diğer ortamların dalları (ör. `PROD,PROD2`). Bilinen bir projede `git ls-remote --heads <depo-adresi>` dalları listeler. | `AZURE_VALUES_BRANCH`, `AZURE_VALUES_OTHER_BRANCHES` |
| Batch metrik exporter’ı | `mlops_batch_*` metriklerini yayımlayan servisin namespace’i; Thanos’ta `count by (namespace) (mlops_batch_job_status)` sorgusu gösterir. Bilinmiyorsa boş bırakılır (bkz. [Batch metrikleri](docs/ozellikler.md#yönetici-görünümü)). | `BATCH_METRICS_NAMESPACE` (işaretsiz) |
| GPU adı ve MIG profilleri | `oc get nodes -o json \| grep -o '"nvidia.com/mig-[^"]*"' \| sort -u` cluster’daki MIG profillerini; `oc get nodes -L nvidia.com/gpu.product` GPU modelini gösterir. İstenmiyorsa varsayılan kalır. | `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES` |
| Ekran dosyasının yolu | Proje listesiyle aynı depo ve dalda bir JSON dosyası. Dosya henüz yoksa Adım 6’da oluşturulur. İstenmiyorsa boş bırakılır. | `AZURE_SCREENS_PATH` |
| Nexus manifest adresi | `{namespace}` ve `{imageId}` aynen kalır; hosted bir depoyu göstermelidir (proxy ya da group değil). Bilinen bir iş için adres elle kurulup `curl -sI <adres>` ile denenebilir; `200` beklenir. Temizlik kuralları “Last downloaded” zamanına göre çalışıyorsa [bu kontrol](#nexus-image-kontrolü) de yapılır. | `NEXUS_MANIFEST_URL_TEMPLATE` |
| Thanos | `oc get svc thanos-querier -n openshift-monitoring`; varsayılan adres çoğu cluster’da doğrudur. | `THANOS_URL` |
| LiteLLM adresi ve anahtarı | `oc get svc -A \| grep -i litellm`; adres `http://<servis>.<namespace>.svc:<port>` biçimindedir. Varsayılan `http://litellm:4000` yalnızca LiteLLM aynı namespace’teyse çözülür. Kullanılmayacaksa adres boş bırakılır ve anahtar satırı silinir. | `LITELLM_URL`, `LITELLM_MASTER_KEY` |
| İzlenen API sürümleri | `oc api-resources \| grep -i -E "kserve\|argoproj\|keda"`; çıktıdaki sürümler dosyadaki `*_RESOURCE` satırlarıyla aynı olmalıdır. | `CRONWORKFLOW_RESOURCE` ve diğerleri |
| Giriş proxy’si imajı | `oc get istag -n openshift oauth-proxy:v4.4`; yoksa mirror’daki `ose-oauth-proxy` imajı yazılır. | oauth-proxy container’ının `image` satırı |
| Uygulama imajı | Adım 2 | dashboard container’ının `image` satırı |

Cluster’dan dışarıya gereken erişim: Azure DevOps sunucusu ve Nexus (ikisi de `https`). Cluster içinde: API sunucusu, Thanos querier ve LiteLLM servisi. LiteLLM’in namespace’inde giriş trafiğini kısıtlayan bir NetworkPolicy varsa `mlops-apps` namespace’inden gelen trafiğe izin verilmelidir.

### Adım 2: İmajı Kurum İçi Registry’ye Alma

Kapalı ağda imaj kurum içi registry’den ve digest ile kullanılır. İnternete çıkabilen bir makinede:

```sh
# Hedef adresi kendi registry'nize göre yazın
skopeo copy --all docker://docker.io/mustafa12/monitor:0.0.55-console docker://registry.example.com/mlops/monitor:0.0.55-console
skopeo inspect --format '{{.Digest}}' docker://registry.example.com/mlops/monitor:0.0.55-console
```

Beklenen: ikinci komut, [Sürümler](#sürümler) tablosundaki digest’i yazar. Dosyadaki `image` satırı `registry.example.com/mlops/monitor@sha256:<digest>` olur. `skopeo` yoksa `oc image mirror docker.io/mustafa12/monitor:0.0.55-console registry.example.com/mlops/monitor:0.0.55-console --keep-manifest-list=true` aynı işi yapar.

İmaj kaynak koddan da derlenebilir: `Dockerfile` içindeki üç `FROM` satırı kurum içi mirror’a çevrilir (digest’ler aynı kalır) ve `docker buildx build --platform linux/amd64 -t registry.example.com/mlops/monitor:0.0.55-console --push .` çalıştırılır.

Registry kimlik doğrulaması istiyorsa, ilk `oc apply` sonrasında pull secret ServiceAccount’a bağlanır: `oc secrets link mlops-dashboard <pull-secret-adı> --for=pull -n mlops-apps`.

### Adım 3: Kurulum Dosyasını Doldurma

```sh
cp deploy/install.example.yaml deploy/install.prod.yaml
openssl rand -hex 16                             # session_secret için 32 karakter
```

`deploy/install.prod.yaml` içinde `# <-- DEĞİŞTİR` ile işaretli her satır Adım 1’deki değerlerle doldurulur ve doldurulan satırdan işaret silinir. Satırların açıklaması: [Tek Dosyayla Kurulum](#tek-dosyayla-kurulum). Yetki listelerinin yazımı: [Yetki Dosyası](#3-yetki-dosyası).

```sh
grep -n -E "<-- DEĞİŞTİR|DEGISTIR|CLUSTER\.DOMAIN|/path/to|ORG/PROJECT|example\.com" deploy/install.prod.yaml
```

Beklenen: çıktı boştur. Çıktıda satır varsa o satır hâlâ örnek değer taşıyordur.

Uygulama zaten kuruluysa ve Secret’ı (`mlops-dashboard-secrets`) değiştirmek istemiyorsanız, dosyadaki `kind: Secret` + `name: mlops-dashboard-secrets` belgesini silin; yoksa `oc apply` Secret’ı dosyadaki değerlerle değiştirir.

### Adım 4: Yedek Ve Kuru Çalıştırma

Uygulama `0.0.37` olarak zaten kuruluysa önce [Eski Sürümden (0.0.37) Geçiş](#eski-sürümden-0037-geçiş) bölümünü okuyun: bu kurulumla giriş zorunlu olur.

```sh
# Uygulama zaten kuruluysa: geri dönüş için mevcut hâli saklayın
oc get deployment,service,route,configmap -n mlops-apps -o yaml > mlops-dashboard-yedek.yaml

# Cluster'a dokunmadan ne oluşacağını görün
oc apply --dry-run=server -f deploy/install.prod.yaml
```

Beklenen: her nesne için `created (server dry run)` ya da `configured (server dry run)` satırı; hata yok. `forbidden` hatası cluster-admin olmadığınızı gösterir. İlk kurulumda namespace henüz olmadığı için `namespaces "mlops-apps" not found` hatası görülür: önce `oc create namespace mlops-apps` çalıştırın ya da `--dry-run=client` kullanın.

### Adım 5: Uygulama Ve Doğrulama

```sh
oc apply -f deploy/install.prod.yaml
oc rollout status deployment/mlops-dashboard -n mlops-apps --timeout=5m
oc get pods -n mlops-apps -l app.kubernetes.io/name=mlops-dashboard
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps | grep -E "access:|listening|warning"
oc get route mlops-dashboard -n mlops-apps -o jsonpath='https://{.spec.host}{"\n"}'
```

Beklenen:

- `deployment "mlops-dashboard" successfully rolled out` ve pod `2/2 Running`.
- Log’da okunan yetki listeleri ve dinleme satırı: `access: viewers ["risk-ekibi"], managers ["yonetim"], editors ["mlops-team"]` (`managers` yazılmadıysa `managers []`) ve `dashboard listening on 127.0.0.1:8080`. Listeler dosyaya yazdığınızla aynı olmalıdır; herkes için `everyone` yazar.
- Route adresi tarayıcıda OpenShift giriş ekranını açar.

Üç kullanıcıyla denenir:

| Kullanıcı | Beklenen |
|---|---|
| `editors` listesindeki gruptan biri | Üst barda “MLOps \| Yönetici” anahtarı; MLOps görünümü ve LiteLLM sayfaları açılır. |
| `managers` ya da `viewers` listesindeki gruptan biri (editör değil) | Doğrudan Yönetici özeti; anahtar, MLOps sayfaları ve **Bu sayfayı düzenle** yok. |
| İki listede de olmayan biri | “Bu uygulamayı görme yetkiniz yok” sayfası. |

### Adım 6: Kurulum Sonrası Kontroller

Editör olarak girip sol menünün altındaki kaynak durumlarına bakın; hepsi “Hazır” olmalıdır.

| Kaynak | Hazır değilse |
|---|---|
| Kubernetes kaynakları, Pod’lar | `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps`; CRD sürümü farklıysa ilgili `*_RESOURCE` satırı. |
| Proje listesi | `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` ve PAT. Log’da `HTTP 401`/`403` yetki, `HTTP 404` adres ya da yol, `HTTP 302`/`203` giriş sayfasına yönlendirme (PAT geçersiz) demektir. |
| Nexus registry | `NEXUS_MANIFEST_URL_TEMPLATE`; Batch sayfasında bir işin image satırındaki adres tarayıcıda denenir. |
| Thanos (ölçek geçmişi), Thanos (yönetici metrikleri) | `THANOS_URL`; `oc get clusterrolebinding mlops-dashboard-mlops-apps-monitoring-view`. İlk 7 günlük geçmişin okunması birkaç dakika sürer. |
| Proje values.yaml | `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps \| grep "values source"`: okunamayan her dosya için namespace, dal ve neden; her turda sayılar (`own_read`, `own_without_file`, `failed`) yazar. |

Sonra özellikler tek tek denenir:

1. **Batch tabloları.** Batch sayfasında “Girdi → Çıktı” sütunu, CronWorkflow’ları `INPUT_*`/`OUTPUT_*` ortam değişkenlerini taşıyan işlerde dolu olmalıdır. Bir işin değişkenleri `oc get cronworkflow <ad> -n <namespace> -o yaml` ile görülebilir.
2. **Ekip ve ortamlar.** Projeler sayfasında projelerin ekibi ve ortamları (`UAT`, `PROD`, …) görünür; açılan projede bu ortamın kayıtları ve her `imageId` için Nexus durumu vardır.
3. **Ortak ekran dosyası.** `AZURE_SCREENS_PATH` verildiyse ve dosya henüz yoksa, depoya şu içerikle eklenir (bunu kullanıcı yapar):

   ```json
   { "version": 1, "screens": [] }
   ```

   Dosya yokken ekran sayfalarının üstünde “Ortak ekranlar” uyarısı görünür; dosya eklendikten sonra en geç `PROJECT_REFRESH_INTERVAL` (5 dakika) içinde kaybolur.
4. **Yönetici sayfasını düzenleme.** Yönetici görünümünde bir sayfada **Bu sayfayı düzenle** → kartları değiştir → **Kaydet** → **Dışa aktar**; JSON ekran dosyasının `screens` listesine eklenir ve commit edilir. Beş dakika içinde sayfa herkes için yeni hâliyle görünür. Adımlar: [docs/ekranlar.md](docs/ekranlar.md#yönetici-sayfalarını-düzenleme).
5. **LiteLLM.** MLOps görünümünde LiteLLM sayfaları anahtar, takım ve model listelerini gösterir. “LiteLLM verisi alınamadı” uyarısı adres, anahtar ya da NetworkPolicy sorunudur.

### Adım 7: E-Posta Raporlarını Açma (İsteğe Bağlı)

Bu adım e-posta raporlarını (`0.0.52` ve sonrası) açar. Atlanırsa özellik kapalı kalır, uygulama başka bir şey için SMTP’ye bağlanmaz. Ayarların anlamı: [E-Posta Raporları](docs/eposta.md#e-posta-raporları).

**Asistan için ek kurallar** (yukarıdaki [Asistan İçin Kurallar](#asistan-i̇çin-kurallar) da geçerlidir):

- Değerleri **kullanıcıdan iste**, tahmin etme. Örnek adları (`smtp.sirket.example`, `sirket.example`) gerçek değer sanma.
- SMTP parolasını sohbete, dosyaya ya da komut satırına yazdırma; Secret’ı kullanıcı aşağıdaki `read -rs` komutuyla kendi terminalinde oluşturur.
- `SMTP_TLS=none` ve `SMTP_ALLOW_PLAIN=on` yalnız kullanıcı “küme içi, şifresiz relay” dediğinde yazılır. Bir hatayı geçmek için şifrelemeyi kapatma; sertifika denetimini kapatan bir ayar zaten yoktur.
- `MAIL_ALLOWED_DOMAINS`’e yalnız kullanıcının adını verdiği alan adlarını yaz; `*`, `gmail.com` gibi genel alan adları ya da “her ihtimale karşı” eklenen alan adları yazma.
- Deneme gönderimi yalnız kullanıcının verdiği deneme adresine yapılır.

**7.1. Kullanıcıdan alınacak bilgiler**

| Bilgi | Örnek | Ayar | Not |
|---|---|---|---|
| SMTP sunucusu (ad ya da IP, port yok) | `smtp.sirket.example` | `SMTP_HOST` | Sertifika bu ada göre denetlenir; IP verilirse sertifika o IP’yi taşımalıdır. |
| Port ve bağlantı türü | `587` + STARTTLS | `SMTP_PORT`, `SMTP_TLS` | `587` → `starttls`; `465` → `tls`; küme içi şifresiz relay `25` → `none` (+ `SMTP_ALLOW_PLAIN=on`). |
| Kimlik doğrulama var mı | evet / hayır | Secret `mlops-dashboard-mail` | Relay kümeye IP ile güveniyorsa “hayır”; Secret oluşturulmaz. Microsoft 365’te hesabın “SMTP AUTH” izni açık olmalıdır. |
| Gönderen adres | `rapor@sirket.example` | `SMTP_FROM` | Sunucunun bu hesap ya da relay için kabul ettiği adres. |
| Alıcı alan adları | `sirket.example` | `MAIL_ALLOWED_DOMAINS` | Virgülle, küçük harf, birebir (`alt.sirket.example` ayrı yazılır). |
| Deneme alıcısı | `ayse.yilmaz@sirket.example` | (yalnız 7.5) | Alan adı yukarıdaki listede olmalı. |

**7.2. SMTP kimliği (yalnız kimlik doğrulama varsa).** Kullanıcı kendi terminalinde çalıştırır; parola ekrana, kabuk geçmişine ve `oc`’nin komut satırına düşmez:

```sh
umask 077
read -r  SMTP_USER   # kullanıcı adı, ör. rapor@sirket.example
read -rs SMTP_PASS   # parola (ekranda görünmez)
printf '%s' "$SMTP_PASS" > /tmp/smtp-password   # printf kabuğun içindedir: parola komut satırına (ps) düşmez
unset SMTP_PASS
oc create secret generic mlops-dashboard-mail -n mlops-apps \
  --from-literal=username="$SMTP_USER" --from-file=password=/tmp/smtp-password
rm -f /tmp/smtp-password
oc get secret mlops-dashboard-mail -n mlops-apps -o go-template='{{range $k, $v := .data}}{{$k}}{{"\n"}}{{end}}'
```

Beklenen: son komut yalnız anahtar adlarını, her satırda bir tane, `password` ve `username` yazar (değerleri değil). Secret `APP_NAME` farklıysa `<APP_NAME>-mail` adını alır (Template’te `MAIL_SECRET_NAME`). Parola değişince yalnız bu Secret yeniden oluşturulur (`oc delete secret … && oc create secret …`) ve 7.4’teki `rollout restart` çalıştırılır.

**7.3. Ayarları yazma.** Kurulum hangi yolla yapıldıysa o dosya düzenlenir.

- **Tek dosya** (`deploy/install.prod.yaml`): `mlops-dashboard-config` ConfigMap’indeki satırlar:

  ```yaml
  MAIL_ENABLED: "on"
  SMTP_HOST: "smtp.sirket.example"        # 7.1
  SMTP_PORT: "587"
  SMTP_TLS: "starttls"
  SMTP_ALLOW_PLAIN: "off"
  SMTP_FROM: "rapor@sirket.example"
  MAIL_ALLOWED_DOMAINS: "sirket.example"
  ```

  ```sh
  oc apply --dry-run=server -f deploy/install.prod.yaml && oc apply -f deploy/install.prod.yaml
  ```

- **Parametre dosyası** (`deploy/params.prod.env`): dosyadaki yorumlu `MAIL_ENABLED`, `SMTP_*`, `MAIL_ALLOWED_DOMAINS` satırları açılıp doldurulur (aynı değerler, tırnaksız), sonra:

  ```sh
  oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -
  ```

**7.4. Yeniden başlatma ve açılış satırı.** Ayarlar ortam değişkeni olarak okunduğu için pod yeniden başlatılır:

```sh
oc rollout restart deployment/mlops-dashboard -n mlops-apps
oc rollout status deployment/mlops-dashboard -n mlops-apps --timeout=5m
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps | grep -E "mail:|SMTP_|MAIL_"
```

Beklenen satır: `mail: on, SMTP smtp.sirket.example:587 (starttls), 1 recipient domains, SMTP AUTH: true` (Secret yoksa `SMTP AUTH: false`). Bu satır **bağlantı denemez**, yalnız ayarların okunduğunu gösterir. Pod açılmıyorsa (`CrashLoopBackOff`) önceki konteynerin logu (`oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps --previous`) ayarın hangisinin yanlış olduğunu yazar:

| Log | Düzeltme |
|---|---|
| `SMTP_HOST must be the SMTP server's host name or IP address` | Port ya da `smtp://` yazılmış; yalnız ad. |
| `SMTP_TLS=none … needs SMTP_ALLOW_PLAIN=on` | Şifresiz bağlantı istenmiyorsa `SMTP_TLS=starttls`; isteniyorsa (yalnız küme içi relay) kullanıcıya sorup `SMTP_ALLOW_PLAIN=on`. |
| `SMTP_FROM must be one bare e-mail address` | Ad içermeyen tek adres: `rapor@sirket.example`. |
| `MAIL_ALLOWED_DOMAINS is required` / `takes lower-case domain names` | En az bir alan adı, küçük harf, `@` ve `*` olmadan. |
| `SMTP_USERNAME and SMTP_PASSWORD must be given together` | Secret’ta iki anahtar da olmalı (`username`, `password`); 7.2. |

**7.5. Deneme gönderimi.** Editör olarak girilir: MLOps görünümü → **E-posta raporları** → **Yeni gönderim** → şablon **Haftalık batch raporu** (ya da LLM, LiteLLM), alıcı yalnız deneme adresi → **Kaydet** → satırda **Şimdi gönder**. Sonra:

```sh
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps --since=5m | grep "mail: audit"
```

Beklenen: `mail: audit: sent schedule <id> (template haftalik-batch) by user "<editör>" to 1 recipients` ve deneme kutusunda “Haftalık Batch Raporu · <tarihler>” konulu e-posta (gelmediyse önce gereksiz/karantina klasörüne bakılır). Başarısızsa satır `… failed: <neden>` biçimindedir; tabloda neden ve çözüm:

| `failed:` sonrası | Anlamı | Yapılacak |
|---|---|---|
| `timeout` ya da `connection refused`, `no such host` | Pod sunucuya ulaşamıyor. | Adın küme içinden çözüldüğünü ve `SMTP_HOST:SMTP_PORT`’a çıkışın açık olduğunu (EgressFirewall, şirket güvenlik duvarı) ağ ekibiyle doğrula. NetworkPolicy çıkışı kısıtlamaz. |
| `the SMTP server does not offer STARTTLS` | Sunucu bu portta STARTTLS sunmuyor. | Sunucu 465’te TLS destekliyorsa `SMTP_TLS=tls`, `SMTP_PORT=465`. Şifresize geçme; yalnız kullanıcı küme içi relay derse 7.1’deki kural. |
| `x509: certificate signed by unknown authority` | Sunucu sertifikası kurum içi CA ile imzalı. | CA’nın imajın güvendiği listeye eklenmesi gerekir (imajı yeniden üretmek); sertifika denetimi kapatılamaz. Kullanıcıya bildir. |
| `x509: certificate is valid for …, not …` | `SMTP_HOST` sertifikadaki adla aynı değil. | Sertifikadaki adı (ya da relay’in asıl adını) `SMTP_HOST`’a yaz. |
| `SMTP AUTH failed` | Kullanıcı adı ya da parola yanlış, ya da hesapta SMTP AUTH kapalı (Microsoft 365). | 7.2’yi yeniden yap; Microsoft 365’te yöneticiden hesap için “Authenticated SMTP” izni iste. |
| `the SMTP server offers no AUTH, but SMTP_USERNAME is set` | Relay kimlik istemiyor. | Secret’ı sil (`oc delete secret mlops-dashboard-mail -n mlops-apps`), 7.4’teki yeniden başlatma. |
| `SMTP reply 530` | Sunucu önce kimlik ya da şifreleme istiyor. | 7.2 (Secret) ve `SMTP_TLS`’i kontrol et. |
| `SMTP reply 550`, `553`, `554` ya da `recipient refused` | Sunucu göndereni ya da alıcıyı reddetti (relay izni yok, `SMTP_FROM` bu hesaba ait değil). | `SMTP_FROM`’u hesabın adresiyle aynı yap ya da posta ekibinden bu adres için relay izni iste. |
| `SMTP reply 421`, `451`, `452` | Geçici ret. | Zamanlanmış gönderim aynı zaman dilimi içinde 3 kez yeniden denenir; **Şimdi gönder** bir dakika sonra yeniden denenebilir. Sürerse posta ekibine bildir. |

**7.6. Gerçek gönderimleri kurma.** Deneme geçince editörler şablonları ve gönderimleri arayüzden kurar (şablon tasarımı, metrik blokları, görünümler: [E-Posta Raporları](docs/eposta.md#e-posta-raporları)). Kapatmak için `MAIL_ENABLED: "off"` yazılıp 7.3–7.4 tekrarlanır; kayıtlı şablon ve gönderimler `mail.json`’da kalır, yeniden açınca geri gelir.

### Adım 8: Ortam Ekleme (İsteğe Bağlı)

Bu adım uygulamanın kendi kümesinin yanında başka OpenShift kümelerini (ortamları) de salt okunur izlemesini sağlar (`0.0.53` ve sonrası). Atlanırsa uygulama yalnız kendi kümesini okur. Kavramlar ve kurallar: [Ortamlar](docs/ortamlar.md#ortamlar).

Örnekte uygulama `prod2` kümesinde çalışır ve dört uzak küme eklenir: `prod`, `prod3` (LiteLLM yok), `sandbox` (yalnız editörler görür) ve `dr`. Bütün adresler uydurmadır (`*.sirket.example`). Sıra:

1. **8.2** uygulamanın kümesinde ön kontrol (bir kez).
2. **8.3–8.6** her uzak küme için, sırayla: giriş ve adresler, okuyucu hesap ve token, CA, yetki denetimi. Her küme için bir **Ortam Bilgi Formu** (8.1) doldurulur.
3. **8.7** uygulamanın ağından bütün adreslere erişim (tek geçici pod).
4. **8.8–8.11** uygulamanın kümesinde tek Secret, ortam listesi, yeniden başlatma ve doğrulama.

**Yalnız metrik ortam (geçici, `0.0.55-console`).** Uzak kümenin API’sine (`6443`) uygulamanın ağından henüz izin yoksa ama Thanos ve LiteLLM Route’larına (`443`) ulaşılabiliyorsa, imaj `0.0.55-console` yapılır ve ortamın girdisinde `apiURL` yazılmaz (`thanosURL` o zaman zorunludur). Adımlar aynıdır: 8.4’teki okuyucu hesap ve `<id>.token` yine gerekir (Thanos’a o gönderilir), `<id>.ca.crt` ve `valuesBranch` kuralları değişmez; 8.5 ve 8.7’de API satırının `000` vermesi bu ortam için beklenir. Çalışan: yönetici metrikleri (vLLM, GPU), özel metrikler, dönem raporu, LiteLLM sayfaları ve e-postadaki bu bloklar. Çalışmayan: küme kartları (ekranlarda “N kart gösterilmiyor”), MLOps model, batch ve proje listeleri (“Bu ortamda Kubernetes API bağlantısı yok; yalnız metrikler gösteriliyor.”), ölçek geçmişi, `values.yaml`, e-postada envanter, iş durumu ve açık sorunlar (“Bu dönem için veri yok.”). Ortam seçicide “<ad> · yalnız metrik” görünür; açılış satırı `environment <id>: kubernetes off (metrics only), …` yazar. **Geri dönüş:** `6443` açılınca 8.5–8.7’deki API denetimi yapılır, girdiye `apiURL` eklenir (8.9) ve imaj `0.0.55` yapılır; 8.10’daki yeniden başlatma ikisini birlikte geçirir. Ayrıntı: [Ortamlar](docs/ortamlar.md#yalnız-metrik-ortam-geçici).

Komutlar deponun kök dizininde, `zsh` ya da `bash` ile çalışır. Uzak kümede yalnız salt okunur bir ServiceAccount oluşur; uygulamanın kümesinde bir Secret, bir ConfigMap ve birkaç dakikalık bir test pod’u.

**Asistan için ek kurallar** (yukarıdaki [Asistan İçin Kurallar](#asistan-i̇çin-kurallar) da geçerlidir):

- **Kullanıcıya sor, tahmin etme:** hangi kümeler eklenecek, her birinin kimliği (`id`) ve adı (`name`), `valuesBranch`, `editorsOnly`, LiteLLM okunacak mı ve hangi Route, gerekirse şirket kök CA dosyası. Örnek adları (`sirket.example`, `prod`, `PROD`) gerçek değer sanma.
- **Girişi kullanıcı yapar.** `oc login` parolası ya da token’ı sohbete girmez. `--insecure-skip-tls-verify` kullanma.
- **Doğru küme.** Her komut bloğu o kümenin dosyasını yükleyerek başlar (`. /tmp/ocm/<id>.env` ya da `. /tmp/ocm/yerel.env`) ve ilk çıktısı `oc whoami --show-server`’dır. Adres formdakiyle aynı değilse **dur**, başka komut çalıştırma. Bloklar ayrı kabuklarda çalışabilir: değişkenler hep bu dosyalardan gelir, bir bloğu bölme.
- **Sırları yazdırma.** Token’ı, LiteLLM anahtarını ekrana, sohbete, log’a ya da komut satırına koyma: `cat`/`echo` ile gösterme, ekrana `base64 -d` basma, `oc get secret … -o yaml|json`, `oc describe secret`, `oc extract --to=-`, `wc -c`, `set -x` kullanma; `--token=<değer>`, `--from-literal=<sır>`, `-H "Authorization: Bearer <değer>"` yazma. Sırlar yalnız `/tmp/ocm/secret/` altındaki dosyalardadır; Secret’ın yalnız anahtar adları listelenir. CA sertifikaları sır değildir.
- `read -rs` içeren komutları **kullanıcı kendi terminalinde** çalıştırır.
- **Uzak kümede** yalnız [`deploy/remote-reader.example.yaml`](deploy/remote-reader.example.yaml) uygulanır (namespace yoksa `mlops-apps` oluşturulur). ClusterRole’e fiil ya da kaynak ekleme; `cluster-admin`, `view`, `edit` gibi roller bağlama; başka bir ServiceAccount’un token’ını kullanma; uygulamanın Template’ini orada kurma; Route, NetworkPolicy, EgressFirewall oluşturma ya da değiştirme. Ağ değişikliğini ağ ekibi yapar.
- **Uygulamanın kümesinde** yalnız şunlara dokunulur: Secret ve ConfigMap `mlops-dashboard-environments`, kurulum dosyasındaki `ENVIRONMENT_ID`, `ENVIRONMENT_NAME`, `MEMORY_LIMIT`, `rollout restart` ve 8.7’deki `ocm-netcheck` pod’u (iş bitince silinir).
- Bir hatayı geçmek için güvenliği gevşetme: TLS denetimini kapatan bir ayar yoktur, `http` adres yazılmaz, proxy’nin CA’sı `<id>.ca.crt`’ye eklenmez, `editorsOnly` kullanıcıya sormadan değiştirilmez.
- Her adımın “Beklenen” sonucunu gör; farklıysa o adımın tablosuna bak, tahminle ilerleme. Sonda `/tmp/ocm` silinir (8.11).

**8.1. Ortam Bilgi Formu.** Her uzak küme için bir kopya sohbete yazılır ve adımlar ilerledikçe doldurulur. YAML ve Secret ancak bütün formlar tamamken yazılır. Formda sır olmaz: token ve anahtar için yalnız “var/yok” yazılır.

| Alan | Nereden | Örnek (`prod`) |
|---|---|---|
| Kimlik `id` | Kullanıcı. `a-z`, `0-9`, `-`; en çok 20; bu kümenin `ENVIRONMENT_ID`’si olamaz. Kimlik bağlantılarda saklanır: başka bir küme için yeniden kullanılmaz. | `prod` |
| Ad `name` | Kullanıcı, en çok 40 karakter, tekil. | `Prod` |
| kubeconfig dosyası | Sabit: `$HOME/.kube/ocm-<id>` | `$HOME/.kube/ocm-prod` |
| `apiURL` | 8.3, `oc whoami --show-server` | `https://api.prod.sirket.example:6443` |
| `thanosURL` | 8.3, `thanos-querier` Route’u; yoksa boş (o ortamda metrikler ve raporun Thanos kısmı olmaz). | `https://thanos-querier-openshift-monitoring.apps.prod.sirket.example` |
| `consoleURL` | 8.3, `oc whoami --show-console`; boşsa boş. | `https://console-openshift-console.apps.prod.sirket.example` |
| `litellmURL` | 8.3 + kullanıcı. İsteğe bağlı: LiteLLM yoksa ya da yalnız `http` Route’u varsa **boş**. Sertifikası 8.5’te `trust.pem` ile doğrulanmalıdır (genel kökler ya da `<id>.ca.crt`). | `https://litellm.apps.prod.sirket.example` |
| LiteLLM anahtarı | Kullanıcı (8.6); yalnız `litellmURL` doluysa. | var |
| `valuesBranch` | Kullanıcı; `AZURE_VALUES_REPO_URL_TEMPLATE` doluysa zorunlu (genellikle `AZURE_VALUES_OTHER_BRANCHES`’tan biri). | `PROD` |
| `editorsOnly` | Kullanıcı; sandbox gibi ortamlar için `true`. | `false` |
| `<id>.ca.crt` | 8.5 sonucu: gerekmez / küme CA’ları / küme CA’ları + şirket CA’sı | küme CA’ları |
| Token | 8.4 | var |
| Token yetkisi | 8.6: `list`/`watch` evet, yazma ve Secret hayır, Thanos `HTTP 200` | tamam |
| Uygulamanın ağından | 8.7: API, Thanos, LiteLLM HTTP kodları | `200`, `403`, `200` |

**8.2. Uygulamanın kümesi: ön kontrol.** Çalışma dizini ve bu kümenin dosyası bir kez oluşturulur:

```sh
umask 077
mkdir -p /tmp/ocm/secret && chmod 700 /tmp/ocm /tmp/ocm/secret
cat > /tmp/ocm/yerel.env <<'EOF'
umask 077
export KUBECONFIG=$HOME/.kube/ocm-prod2
EOF
```

Kullanıcı kendi terminalinde girer: `. /tmp/ocm/yerel.env && oc login https://api.prod2.sirket.example:6443`. Sonra:

```sh
. /tmp/ocm/yerel.env
oc whoami --show-server
oc get deployment mlops-dashboard -n mlops-apps -o jsonpath='{.spec.template.spec.containers[?(@.name=="dashboard")].image}{"\n"}'
oc get deployment mlops-dashboard -n mlops-apps -o jsonpath='{range .spec.template.spec.containers[?(@.name=="dashboard")].volumeMounts[*]}{.mountPath}{"\n"}{end}' | grep environment
oc get configmap mlops-dashboard-config -n mlops-apps -o jsonpath='{.data.ENVIRONMENT_ID}{" "}{.data.ENVIRONMENTS_FILE}{"\n"}'
oc get configmap mlops-dashboard-environments -n mlops-apps -o jsonpath='{.data.environments\.yaml}' 2>/dev/null
oc get secret mlops-dashboard-environments -n mlops-apps -o go-template='{{range $k, $v := .data}}{{$k}}{{"\n"}}{{end}}' 2>/dev/null
```

Beklenen:

- Uygulamanın kümesinin adresi; imaj `0.0.53` ya da sonrası (digest ise [Sürümler](#sürümler) tablosuyla karşılaştırılır).
- İki bağlama: `/etc/mlops/environments` ve `/etc/mlops/environment-secrets`; ConfigMap satırı `local /etc/mlops/environments/environments.yaml` (ya da daha önce seçilmiş kimlik). Bunlar yoksa kurulum `0.0.53`’ten önceki bir kurulum dosyasıyla yapılmıştır: önce Adım 3–5 `0.0.53`’ün `deploy/install.example.yaml`’ından üretilen dosyayla (ya da Template ile) yapılır.
- İlk kurulumda son iki komut boştur. Doluysa daha önce eklenmiş ortamlar vardır: listeleri ve anahtarları korunur (8.8 ve 8.9 onları da yazar).

**8.3. Uzak küme: giriş ve adresler.** Her uzak küme için kimliği kullanıcıdan alınır ve o kümenin dosyası oluşturulur (`prod` yerine kimlik):

```sh
cat > /tmp/ocm/prod.env <<'EOF'
umask 077
export KUBECONFIG=$HOME/.kube/ocm-prod
ID=prod
PUBLIC=/etc/ssl/cert.pem
EOF
```

`PUBLIC` bu makinedeki genel kök sertifika dosyasıdır (imajın güvendiği listeye en yakın olan): macOS `/etc/ssl/cert.pem`; Debian/Ubuntu `/etc/ssl/certs/ca-certificates.crt`; RHEL `/etc/pki/tls/certs/ca-bundle.crt`. Kullanıcı kendi terminalinde girer: `. /tmp/ocm/prod.env && oc login https://api.prod.sirket.example:6443`. Sonra:

```sh
. /tmp/ocm/prod.env
oc whoami --show-server
oc whoami --show-console
oc get route thanos-querier -n openshift-monitoring -o jsonpath='https://{.spec.host}{"\n"}'
oc get route -A -o custom-columns='NAMESPACE:.metadata.namespace,NAME:.metadata.name,HOST:.spec.host,TLS:.spec.tls.termination' | grep -i -E '^NAMESPACE|litellm'
oc auth can-i '*' '*' --all-namespaces
oc api-resources | grep -i -E "kserve|argoproj|keda"
```

Beklenen ve forma yazılacak:

- 1. satır `apiURL` (ör. `https://api.prod.sirket.example:6443`): kullanıcının verdiği küme mi? `oc whoami --show-console`’un alan adı (`apps.prod…`) da aynı kümeyi göstermelidir. Değilse dur: yanlış kümeye girilmiştir.
- 2. satır `consoleURL`; boşsa console kapalıdır, alan boş kalır.
- 3. satır `thanosURL`. `NotFound` ise kümede izleme yoktur: `thanosURL` boş kalır.
- LiteLLM satırları: `TLS` sütunu `edge`, `reencrypt` ya da `passthrough` olan Route’un `HOST`’u `https://<HOST>` olarak `litellmURL`’dir. Birden çok satır varsa hangisinin LiteLLM proxy’si olduğunu kullanıcıya sor. Satır yoksa ya da `TLS` `<none>` ise LiteLLM bu kümenin dışından okunamaz: `litellmURL` boş kalır (Route oluşturmak kullanıcının ve LiteLLM ekibinin kararıdır).
- `oc auth can-i` `yes` (cluster-admin). `no` ise kullanıcıya bildir.
- `api-resources` satırlarındaki sürümler uygulamanın ConfigMap’indeki `*_RESOURCE` değerleriyle aynı olmalıdır (bu değerler bütün ortamlar için ortaktır). Farklı ya da eksik olan kaynak o ortamda boş görünür; kullanıcıya bildir.

Bulunan adresler kümenin dosyasına eklenir (LiteLLM yoksa `LITELLM=` boş, Thanos yoksa `THANOS=` boş):

```sh
cat >> /tmp/ocm/prod.env <<'EOF'
API=https://api.prod.sirket.example:6443
THANOS=https://thanos-querier-openshift-monitoring.apps.prod.sirket.example
LITELLM=https://litellm.apps.prod.sirket.example
EOF
```

**8.4. Uzak küme: okuyucu hesap ve token.** Uzak kümeye uygulanan beş nesne aşağıdadır; aynısı [`deploy/remote-reader.example.yaml`](deploy/remote-reader.example.yaml) dosyasındadır ve komutlar o dosyayı uygular (elle kopyalanacaksa bu blok `remote-reader.yaml` olarak kaydedilip aynı komutla uygulanır). Namespace (`mlops-apps`) farklıysa dört yerdeki `namespace: mlops-apps` birlikte değiştirilir. Nesneler:

| Nesne | Ne işe yarar |
|---|---|
| `ServiceAccount/mlops-dashboard-reader` | Uygulamanın uzak kümede kullandığı kimlik; pod’lara token bağlanmaz (`automountServiceAccountToken: false`). |
| `ClusterRole/mlops-dashboard-reader-mlops-apps-remote` | Yalnız `list` ve `watch`: CronWorkflow, Workflow, pod, namespace, InferenceService, ServingRuntime, LLMInferenceService, ScaledObject. `get`, Secret, yazma ve `exec` yoktur. |
| `ClusterRoleBinding/mlops-dashboard-reader-mlops-apps-remote` | Yukarıdaki rolü hesaba bağlar. |
| `ClusterRoleBinding/mlops-dashboard-reader-mlops-apps-monitoring-view` | Thanos metrikleri için OpenShift’in salt okunur `cluster-monitoring-view` rolü. |
| `Secret/mlops-dashboard-reader-token` | Hesabın uzun ömürlü token’ı (`kubernetes.io/service-account-token`); OpenShift `token` ve `ca.crt` alanlarını doldurur. |

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: mlops-dashboard-reader
  namespace: mlops-apps
automountServiceAccountToken: false
---
# list and watch only, on exactly the resources of the local ClusterRole: the
# app reads through informers and never gets one object.
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: mlops-dashboard-reader-mlops-apps-remote
rules:
  - apiGroups: [argoproj.io]
    resources: [cronworkflows, workflows]
    verbs: [list, watch]
  - apiGroups: [""]
    resources: [pods, namespaces]
    verbs: [list, watch]
  - apiGroups: [serving.kserve.io]
    resources: [inferenceservices, servingruntimes, llminferenceservices]
    verbs: [list, watch]
  - apiGroups: [keda.sh]
    resources: [scaledobjects]
    verbs: [list, watch]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: mlops-dashboard-reader-mlops-apps-remote
subjects:
  - kind: ServiceAccount
    name: mlops-dashboard-reader
    namespace: mlops-apps
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: mlops-dashboard-reader-mlops-apps-remote
---
# Read-only metrics through thanos-querier; OpenShift's own role.
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: mlops-dashboard-reader-mlops-apps-monitoring-view
subjects:
  - kind: ServiceAccount
    name: mlops-dashboard-reader
    namespace: mlops-apps
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: cluster-monitoring-view
---
# A long-lived token of the ServiceAccount above (OpenShift fills in token and
# ca.crt). To rotate it: delete this Secret, apply this file again, and copy
# the new token (step 3 above); the app reads the new token without a restart.
apiVersion: v1
kind: Secret
metadata:
  name: mlops-dashboard-reader-token
  namespace: mlops-apps
  annotations:
    kubernetes.io/service-account.name: mlops-dashboard-reader
type: kubernetes.io/service-account-token
```


```sh
. /tmp/ocm/prod.env
oc whoami --show-server
oc get namespace mlops-apps >/dev/null 2>&1 || oc create namespace mlops-apps
oc apply --dry-run=server -f deploy/remote-reader.example.yaml && oc apply -f deploy/remote-reader.example.yaml
oc get secret mlops-dashboard-reader-token -n mlops-apps -o go-template='{{range $k, $v := .data}}{{$k}}{{"\n"}}{{end}}'
oc get secret mlops-dashboard-reader-token -n mlops-apps -o jsonpath='{.data.token}' | base64 -d > /tmp/ocm/secret/$ID.token
test -s /tmp/ocm/secret/$ID.token && echo "$ID.token yazıldı" || echo "$ID.token BOŞ"
```

Beklenen: beş nesne için `created` (ya da `unchanged`/`configured`): `serviceaccount/mlops-dashboard-reader`, `clusterrole.rbac.authorization.k8s.io/mlops-dashboard-reader-mlops-apps-remote`, iki `clusterrolebinding.rbac.authorization.k8s.io/…` (`…-remote`, `…-monitoring-view`), `secret/mlops-dashboard-reader-token`. Anahtar adları `ca.crt`, `namespace`, `token` (değerleri değil) ve `prod.token yazıldı`. Anahtarlar boşsa ya da `BOŞ` yazdıysa OpenShift token’ı henüz doldurmamıştır: on saniye bekleyip son üç satırı yeniden çalıştır. `forbidden` cluster-admin olmadığını gösterir.

Token uzun ömürlüdür; yenileme: 8.12.

**8.5. Uzak küme: CA demeti.** Uygulama bir ortamın `apiURL`, `thanosURL` ve `litellmURL` adreslerinde imajın sistem kök sertifikalarına (genel CA’lar) **ve** varsa `<id>.ca.crt`’ye güvenir. OpenShift’in API sertifikası (`6443`) kümenin kendi API CA’larıyla, Route’ların (Thanos, LiteLLM) sertifikası ingress CA’sıyla imzalıdır; şirket bunları kendi CA’sıyla imzalanmış sertifikalarla değiştirmiş olabilir. Hangisinin gerektiği denenerek bulunur:

```sh
. /tmp/ocm/prod.env
oc whoami --show-server
oc get secret mlops-dashboard-reader-token -n mlops-apps -o jsonpath='{.data.ca\.crt}' | base64 -d > /tmp/ocm/$ID.bundle.crt
oc get configmap default-ingress-cert -n openshift-config-managed -o jsonpath='{.data.ca-bundle\.crt}' >> /tmp/ocm/$ID.bundle.crt
grep -c 'BEGIN CERTIFICATE' /tmp/ocm/$ID.bundle.crt
cat "$PUBLIC" /tmp/ocm/$ID.bundle.crt > /tmp/ocm/$ID.trust.pem
for ca in "$PUBLIC" /tmp/ocm/$ID.trust.pem; do
  echo "== $ca"
  curl -sS -o /dev/null -w "API     %{http_code}\n" --cacert "$ca" "$API/version"
  [ -z "$THANOS" ] || curl -sS -o /dev/null -w "Thanos  %{http_code}\n" --cacert "$ca" "$THANOS/api/v1/query?query=up"
  [ -z "$LITELLM" ] || curl -sS -o /dev/null -w "LiteLLM %{http_code}\n" --cacert "$ca" "$LITELLM/health/liveliness"
done
```

`$ID.bundle.crt` API sunucusunun CA’larını (okuyucu token Secret’ının `ca.crt`’si) ve ingress CA’sını (`default-ingress-cert`) birleştirir; `grep -c` sertifika sayısını yazar (en az 1). `$ID.trust.pem` uygulamanın güvenini taklit eder: genel kökler + demet. Her satır bir HTTP kodu yazar; bağlantı ya da TLS başarısızsa `000` ve bir `curl: (N) …` satırı. API’de `200`, Thanos’ta token gönderilmediği için `401`, `403` ya da `302` beklenir; LiteLLM’de `200`. Bu adımda önemli olan HTTP kodunun gelmesidir (TLS doğrulandı); `curl: (60)` sertifika doğrulanamadı demektir.

| Sonuç | `<id>.ca.crt` | Yapılacak |
|---|---|---|
| `== $PUBLIC` altında API, Thanos ve LiteLLM HTTP kodu verdi | Gerekmez | Hiçbir şey; forma “gerekmez” yaz. |
| `$PUBLIC` altında `curl: (60)`, `trust.pem` altında HTTP kodu | Küme CA’ları | `cp /tmp/ocm/$ID.bundle.crt /tmp/ocm/secret/$ID.ca.crt` |
| İkisinde de `curl: (60)` | Küme CA’ları + şirket CA’sı | Sertifika şirket CA’sıyla imzalıdır (aşağıdaki `openssl` satırı veren kuruluşu gösterir). Kullanıcıdan şirket **kök** CA dosyasını (PEM) iste; `cat <dosya> >> /tmp/ocm/$ID.bundle.crt`, sonra bloğu `cat "$PUBLIC" …` satırından yeniden çalıştır; geçince bir önceki satırdaki `cp`. Sunucunun kendi gönderdiği sertifikayı CA diye ekleme. |
| `curl: (60) … no alternative certificate subject name matches` | — | Adres sertifikadaki adla aynı değil: `API`/`THANOS` 8.3’teki çıktıyla birebir yazılır. |
| `curl: (6)`, `(7)` ya da `(28)` | — | Bu makine kümeye ulaşamıyor (VPN, vekil sunucu). Kullanıcıya sor; bu, uygulamanın ağını göstermez (o 8.7’de). |
| Yalnız LiteLLM satırında `curl: (60)` (API ve Thanos geçti) | Küme CA’ları + LiteLLM’in CA’sı | LiteLLM sertifikası ne genel bir CA ne de demetteki bir CA ile imzalı (ör. ayrı bir şirket CA’sı). `<id>.ca.crt` LiteLLM’e de uygulanır: kullanıcıdan o **kök** CA dosyasını (PEM) iste, `cat <dosya> >> /tmp/ocm/$ID.bundle.crt`, bloğu `cat "$PUBLIC" …` satırından yeniden çalıştır; geçince `cp /tmp/ocm/$ID.bundle.crt /tmp/ocm/secret/$ID.ca.crt`. CA verilemezse `litellmURL` boş bırakılır, forma “LiteLLM yok (sertifika)” yazılır ve kullanıcıya bildirilir. |

Sertifikayı kimin imzaladığını görmek ve aynı denetimi `openssl` ile yapmak için (host ve port adresten):

```sh
openssl s_client -connect api.prod.sirket.example:6443 -servername api.prod.sirket.example </dev/null 2>/dev/null | openssl x509 -noout -issuer -subject
openssl s_client -connect api.prod.sirket.example:6443 -servername api.prod.sirket.example -CAfile /tmp/ocm/prod.trust.pem -verify_return_error </dev/null 2>&1 | grep -E "Verify return code|verify error"
```

`issuer` `kube-apiserver-lb-signer` ya da `ingress-operator@…` gibiyse küme CA’sıdır (demet yeter); bir kuruluş adı taşıyorsa şirket CA’sıdır. Beklenen ikinci satır: `Verify return code: 0 (ok)`.

**8.6. Uzak küme: token yetkisini doğrulama.** Önce yönetici olarak ServiceAccount adına sorulur:

```sh
. /tmp/ocm/prod.env
oc whoami --show-server
SA=system:serviceaccount:mlops-apps:mlops-dashboard-reader
for r in pods namespaces inferenceservices.serving.kserve.io cronworkflows.argoproj.io scaledobjects.keda.sh; do
  echo "list+watch $r: $(oc auth can-i list $r -A --as=$SA 2>/dev/null) $(oc auth can-i watch $r -A --as=$SA 2>/dev/null)"
done
for v in get create update patch delete; do
  echo "$v pods: $(oc auth can-i $v pods -A --as=$SA 2>/dev/null)"
done
echo "get secrets: $(oc auth can-i get secrets -A --as=$SA 2>/dev/null)"
echo "list secrets: $(oc auth can-i list secrets -A --as=$SA 2>/dev/null)"
echo "exec pods: $(oc auth can-i create pods --subresource=exec -A --as=$SA 2>/dev/null)"
```

Beklenen: `list+watch` satırlarının hepsi `yes yes`; `get`, `create`, `update`, `patch`, `delete pods`, iki Secret satırı ve `exec` `no`. Fazladan bir `yes` varsa başka bir bağlama bu hesaba (ya da bütün ServiceAccount’lara) yetki veriyordur: dur, kullanıcıya bildir; hiçbir şeyi silme.

Sonra token’ın kendisiyle, token komut satırına düşmeden: geçici bir kubeconfig token dosyasının **yolunu** taşır, Thanos isteğinin başlığı bir dosyadan okunur (`printf` kabuğun içindedir):

```sh
. /tmp/ocm/prod.env
cat > /tmp/ocm/$ID.kubeconfig <<EOF
apiVersion: v1
kind: Config
clusters:
- name: remote
  cluster:
    server: $API
    certificate-authority: /tmp/ocm/$ID.trust.pem
users:
- name: reader
  user:
    tokenFile: /tmp/ocm/secret/$ID.token
contexts:
- name: reader
  context: {cluster: remote, user: reader}
current-context: reader
EOF
oc --kubeconfig=/tmp/ocm/$ID.kubeconfig whoami
oc --kubeconfig=/tmp/ocm/$ID.kubeconfig auth can-i list pods -A
oc --kubeconfig=/tmp/ocm/$ID.kubeconfig auth can-i delete pods -A
oc --kubeconfig=/tmp/ocm/$ID.kubeconfig auth can-i get secrets -A
printf 'Authorization: Bearer %s\n' "$(cat /tmp/ocm/secret/$ID.token)" > /tmp/ocm/$ID.auth
[ -z "$THANOS" ] || curl -sS --cacert /tmp/ocm/$ID.trust.pem -H @/tmp/ocm/$ID.auth -w '\nHTTP %{http_code}\n' "$THANOS/api/v1/query?query=up" | grep -o -e '"metric":' -e 'HTTP [0-9]*' | sort | uniq -c
rm -f /tmp/ocm/$ID.auth
```

Beklenen: `system:serviceaccount:mlops-apps:mlops-dashboard-reader`, `yes`, `no`, `no`; Thanos için iki satır: `<N> "metric":` (N sıfırdan büyük, bulunan seri sayısı) ve `1 HTTP 200`. `HTTP 401`: token yanlış ya da silinmiş (8.4’ü yeniden yap). `HTTP 403`: `cluster-monitoring-view` bağlaması eksik (8.4’teki `oc apply`’ı yeniden çalıştır). `x509`/`curl: (60)`: 8.5’e dön. `oc whoami` `Unauthorized` yazarsa token geçersizdir.

**LiteLLM anahtarı** (yalnız `litellmURL` doluysa). Salt okunur bir anahtar (`proxy_admin_viewer` rolünde bir kullanıcının anahtarı) önerilir; anahtarı kullanıcı LiteLLM yöneticisinden alır, asistan kümedeki LiteLLM Secret’ından master key çıkarmaz. Kullanıcı kendi terminalinde:

```sh
. /tmp/ocm/prod.env
read -rs LITELLM_KEY   # anahtar (ekranda görünmez)
printf '%s' "$LITELLM_KEY" > /tmp/ocm/secret/$ID.litellm-key   # printf kabuğun içindedir: anahtar komut satırına (ps) düşmez
unset LITELLM_KEY
```

Sonra anahtar denenir (yalnız HTTP kodu yazılır):

```sh
. /tmp/ocm/prod.env
printf 'Authorization: Bearer %s\n' "$(cat /tmp/ocm/secret/$ID.litellm-key)" > /tmp/ocm/$ID.auth
curl -sS -o /dev/null -w "model/info     %{http_code}\n" --cacert /tmp/ocm/$ID.trust.pem -H @/tmp/ocm/$ID.auth "$LITELLM/model/info"
curl -sS -o /dev/null -w "daily/activity %{http_code}\n" --cacert /tmp/ocm/$ID.trust.pem -H @/tmp/ocm/$ID.auth "$LITELLM/user/daily/activity?start_date=$(date +%Y-%m-01)&end_date=$(date +%Y-%m-01)&page=1&page_size=1"
rm -f /tmp/ocm/$ID.auth
```

Beklenen: iki satırda `200`. `401`/`403`: anahtar yanlış ya da yetkisiz, kullanıcı anahtarı yeniden girer. `daily/activity 404`: bu LiteLLM sürümünde günlük harcama API’si yok; LiteLLM sayfaları çalışır, dönem raporunun LiteLLM kısmı boş kalır.

**LiteLLM ortam başına isteğe bağlıdır.** `litellmURL` yazılan (ve anahtarı Secret’ta olan) ortamın LiteLLM sayfaları kendi LiteLLM’inden okunur; harcama, LiteLLM isteği ve token rakamları o ortamın dönem raporunda ve o ortamı seçen e-posta gönderimlerinde görünür. `litellmURL` yazılmayan ortamda LiteLLM sayfaları “Bu ortamda LiteLLM adresi ayarlı değil (environments.yaml: litellmURL).” der, raporda ve e-postalarda LiteLLM rakamı olmaz; ortamın geri kalanı etkilenmez. Anahtar yalnız kendi ortamının adresine gönderilir.

8.3–8.6 eklenecek her uzak küme için tekrarlanır.

**8.7. Uygulamanın ağından erişim.** Kullanıcının makinesi uzak kümelere ulaşabilir ama uygulamanın pod’u ulaşamayabilir (EgressFirewall, şirket güvenlik duvarı, DNS, proxy). Uygulamanın imajında kabuk ve `curl` olmadığı için uygulamanın namespace’inde birkaç dakikalık bir test pod’u açılır. Pod uygulamanın etiketlerini taşımaz (Service ona trafik göndermez), ServiceAccount token’ı bağlanmaz ve sır taşımaz: yalnız ağ ve TLS denenir (token 8.6’da denendi).

```sh
. /tmp/ocm/yerel.env
oc whoami --show-server
oc set env deployment/mlops-dashboard -c dashboard -n mlops-apps --list | grep -i proxy
oc get configmap mlops-dashboard-config -n mlops-apps -o yaml | grep -i proxy
oc get egressfirewall -n mlops-apps 2>/dev/null
oc get networkpolicy -n mlops-apps -o custom-columns='NAME:.metadata.name,TYPES:.spec.policyTypes'
oc get istag tools:latest -n openshift -o jsonpath='{.image.dockerImageReference}{"\n"}'
```

Beklenen:

- İki `proxy` satırı boş: uygulama uzak kümelere doğrudan bağlanır. Satır varsa (`HTTPS_PROXY`, `NO_PROXY`) aynı satırlar aşağıdaki pod’un `env:` listesine aynen eklenir. TLS’i açan bir proxy token’ı görürdü: o durumda uzak `apiURL`, `thanosURL`, `litellmURL` host’larının `NO_PROXY`’de olması gerekir ([Ortamlar](docs/ortamlar.md#ortamlar), Bellek ve ağ); bunu kullanıcı ve ağ ekibi karara bağlar.
- `egressfirewall` yok ya da kuralları uzak host’lara `6443` ve `443` çıkışına izin veriyor. NetworkPolicy listesinde `mlops-dashboard  [Ingress]`; `Egress` içeren başka bir politika varsa onun kuralları da uzak adreslere izin vermelidir.
- Son satır OpenShift’in `tools` imajı. `NotFound` ya da pod `ImagePullBackOff` olursa kullanıcıdan içinde `curl` olan ve kümenin çekebildiği bir imaj iste; imaj uydurma.

```sh
. /tmp/ocm/yerel.env
TOOLS=$(oc get istag tools:latest -n openshift -o jsonpath='{.image.dockerImageReference}')
oc create -n mlops-apps -f - <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: ocm-netcheck
  labels: {app.kubernetes.io/name: ocm-netcheck}
spec:
  restartPolicy: Never
  activeDeadlineSeconds: 1800
  automountServiceAccountToken: false
  securityContext:
    runAsNonRoot: true
    seccompProfile: {type: RuntimeDefault}
  containers:
    - name: check
      image: $TOOLS
      command: ["sleep", "1800"]
      securityContext:
        allowPrivilegeEscalation: false
        capabilities: {drop: [ALL]}
      resources:
        requests: {cpu: 10m, memory: 32Mi}
        limits: {cpu: 200m, memory: 128Mi}
EOF
oc wait pod/ocm-netcheck -n mlops-apps --for=condition=Ready --timeout=3m
oc exec ocm-netcheck -n mlops-apps -- sh -c 'command -v curl'
```

Beklenen: `pod/ocm-netcheck created` (PodSecurity uyarısı yazabilir; hata değilse sorun yoktur), `condition met` ve `curl`’ün yolu. `activeDeadlineSeconds` pod’u unutulsa da 30 dakikada durdurur.

Her uzak küme için (kümenin dosyası yalnız değişkenler için yüklenir, `KUBECONFIG` yeniden uygulamanın kümesine çevrilir):

```sh
. /tmp/ocm/prod.env; . /tmp/ocm/yerel.env
oc whoami --show-server
CA=/dev/null; [ -f /tmp/ocm/secret/$ID.ca.crt ] && CA=/tmp/ocm/secret/$ID.ca.crt
oc exec -i ocm-netcheck -n mlops-apps -- sh -c "cat /etc/pki/tls/certs/ca-bundle.crt - > /tmp/$ID.trust.pem" < $CA
oc exec ocm-netcheck -n mlops-apps -- curl -sS --connect-timeout 10 -o /dev/null -w "API     %{http_code}\n" --cacert /tmp/$ID.trust.pem "$API/version"
[ -z "$THANOS" ] || oc exec ocm-netcheck -n mlops-apps -- curl -sS --connect-timeout 10 -o /dev/null -w "Thanos  %{http_code}\n" --cacert /tmp/$ID.trust.pem "$THANOS/api/v1/query?query=up"
[ -z "$LITELLM" ] || oc exec ocm-netcheck -n mlops-apps -- curl -sS --connect-timeout 10 -o /dev/null -w "LiteLLM %{http_code}\n" --cacert /tmp/$ID.trust.pem "$LITELLM/health/liveliness"
```

Pod’daki güven, uygulamanınki gibidir: genel kökler + varsa `<id>.ca.crt` (CA sır değildir), API, Thanos ve LiteLLM için. `/etc/pki/tls/certs/ca-bundle.crt` RHEL tabanlı imajların yoludur; kullanıcının verdiği imaj Debian tabanlıysa `/etc/ssl/certs/ca-certificates.crt` yazılır. Beklenen: `API 200`, `Thanos 401`/`403`/`302` (token gönderilmez), `LiteLLM 200`. Herhangi bir HTTP kodu ağın ve TLS’in tamam olduğunu gösterir; forma yazılır.

| `curl` hatası | Anlamı | Yapılacak |
|---|---|---|
| `(6) Could not resolve host` | Uygulamanın kümesi uzak adı çözemiyor. | DNS’i ağ ekibi düzeltir. `/etc/hosts` ya da IP adresi yazılmaz (sertifika ada göre denetlenir). |
| `(7) Failed to connect`, `(28) Connection timed out` | Çıkış kapalı. | EgressFirewall (`oc get egressfirewall -n mlops-apps -o yaml`), `Egress` NetworkPolicy ya da şirket güvenlik duvarı; hedef host ve port (`6443`, `443`) ile ağ ekibine bildir. Asistan kural eklemez. |
| `(56)` ya da `Received HTTP code 403 from proxy after CONNECT` | Proxy bu adrese izin vermiyor. | Host’un `NO_PROXY`’ye ya da proxy izin listesine eklenmesi: kullanıcı ve ağ ekibi. |
| `(60) SSL certificate problem` (8.5’te geçtiği hâlde) | Arada TLS’i açan bir cihaz ya da proxy var, ya da imajın kökleri makinedekinden farklı. | Proxy’nin CA’sı eklenmez; ağ ekibinden doğrudan yol (`NO_PROXY`) istenir. LiteLLM satırıysa `litellmURL` boş bırakılır. |

Pod ağı ile node ağını ayırmak gerekirse (yalnız tanı için): `oc debug node/<node> -- chroot /host curl -sS --connect-timeout 10 -o /dev/null -w '%{http_code}\n' https://api.prod.sirket.example:6443/version`. Node host ağını kullanır, EgressFirewall ona uygulanmaz; node geçip pod geçmiyorsa sorun EgressFirewall ya da egress IP’dir. Orada `curl: (60)` ağın açık olduğunu gösterir (node’un CA’sı yoktur); `-k` kullanılmaz.

Bütün kümeler denenince pod silinir:

```sh
. /tmp/ocm/yerel.env
oc delete pod ocm-netcheck -n mlops-apps --wait=false
oc get pod ocm-netcheck -n mlops-apps
```

Beklenen: `pod "ocm-netcheck" deleted`; birkaç saniye sonra son komut `NotFound`.

**8.8. Tek Secret (uygulamanın kümesinde).** Bütün ortamların sırları tek Secret’ta durur; anahtarlar `/tmp/ocm/secret/` dizinindeki dosya adlarıdır, değerler komut satırına çıkmaz:

```sh
. /tmp/ocm/yerel.env
oc whoami --show-server
ls /tmp/ocm/secret
oc get secret mlops-dashboard-environments -n mlops-apps -o go-template='{{range $k, $v := .data}}{{$k}}{{"\n"}}{{end}}' 2>/dev/null
```

Beklenen: `ls` her ortam için `<id>.token`; 8.5’te gerekenler için `<id>.ca.crt`; yalnız `litellmURL`’ü olanlar için `<id>.litellm-key`. Örnekte: `dr.litellm-key  dr.token  prod.ca.crt  prod.litellm-key  prod.token  prod3.ca.crt  prod3.token  sandbox.ca.crt  sandbox.token`. Dizinde başka dosya olmamalıdır. Son komut boşsa Secret yoktur:

```sh
. /tmp/ocm/yerel.env
# Secret yoksa:
oc create secret generic mlops-dashboard-environments -n mlops-apps --from-file=/tmp/ocm/secret/
# Secret varsa (dizindeki anahtarlar eklenir ya da yenilenir, öteki ortamların anahtarları kalır):
oc set data secret/mlops-dashboard-environments -n mlops-apps --from-file=/tmp/ocm/secret/
oc get secret mlops-dashboard-environments -n mlops-apps -o go-template='{{range $k, $v := .data}}{{$k}}{{"\n"}}{{end}}'
```

Beklenen: son komut yalnız anahtar adlarını yazar, `ls` ile aynı (ve önceden eklenmiş ortamlarınki). `oc apply` kullanılmaz: Secret’ın içeriğini `last-applied-configuration` notuna kopyalar. `APP_NAME` farklıysa Secret `<APP_NAME>-environments` adını alır (Template’te `ENVIRONMENTS_SECRET_NAME`). Secret pod’a `/etc/mlops/environment-secrets/` altına salt okunur bağlanır.

**8.9. Ortam listesi ve bu kümenin adı.** Formlar tamamlanınca örnek kopyalanır ve formlara göre düzenlenir (daha önce eklenmiş ortamlar varsa onlar da listede kalır; en çok 8):

```sh
cp deploy/environments.example.yaml deploy/environments.prod.yaml
```

Örnekteki dört ortamın dolu hâli (yorumlar silinebilir):

```yaml
environments:
  - id: prod
    name: Prod
    apiURL: https://api.prod.sirket.example:6443
    thanosURL: https://thanos-querier-openshift-monitoring.apps.prod.sirket.example
    litellmURL: https://litellm.apps.prod.sirket.example
    consoleURL: https://console-openshift-console.apps.prod.sirket.example
    valuesBranch: PROD
    editorsOnly: false
  - id: prod3
    name: Prod3
    apiURL: https://api.prod3.sirket.example:6443
    thanosURL: https://thanos-querier-openshift-monitoring.apps.prod3.sirket.example
    consoleURL: https://console-openshift-console.apps.prod3.sirket.example
    valuesBranch: PROD3
  - id: sandbox
    name: Sandbox
    apiURL: https://api.sandbox.sirket.example:6443
    thanosURL: https://thanos-querier-openshift-monitoring.apps.sandbox.sirket.example
    valuesBranch: SANDBOX
    editorsOnly: true
  - id: dr
    name: DR
    apiURL: https://api.dr.sirket.example:6443
    thanosURL: https://thanos-querier-openshift-monitoring.apps.dr.sirket.example
    litellmURL: https://litellm.apps.dr.sirket.example
    consoleURL: https://console-openshift-console.apps.dr.sirket.example
    valuesBranch: DR
```

Alan adları büyük-küçük harfe duyarlıdır (`apiURL`, `thanosURL`, `litellmURL`, `consoleURL`, `valuesBranch`, `editorsOnly`). Boş bir isteğe bağlı alan satırıyla birlikte silinir. Denetim ve uygulama:

```sh
. /tmp/ocm/yerel.env
oc whoami --show-server
grep -n -E "sirket\.example|http://" deploy/environments.prod.yaml
KEYS=$(oc get secret mlops-dashboard-environments -n mlops-apps -o go-template='{{range $k, $v := .data}}{{$k}}{{" "}}{{end}}')
for id in $(grep -E '^ *- id:' deploy/environments.prod.yaml | awk '{print $3}'); do
  case " $KEYS " in *" $id.token "*) echo "$id: token var";; *) echo "$id: TOKEN YOK";; esac
done
oc create configmap mlops-dashboard-environments -n mlops-apps \
  --from-file=environments.yaml=deploy/environments.prod.yaml --dry-run=client -o yaml | oc apply -f -
```

Beklenen: `grep` boş (şirketin alan adı gerçekten `sirket.example` değilse); her ortam için `token var`; `configmap/mlops-dashboard-environments created` (ya da `configured`). ConfigMap pod’a `/etc/mlops/environments/environments.yaml` olarak bağlanır.

Bu kümenin kimliği, adı ve bellek sınırı da yazılır. Her uzak ortam yaklaşık `256Mi` getirir: `MEMORY_LIMIT` = `512Mi` + ortam sayısı × `256Mi` (dört ortamda `1536Mi`).

- **Tek dosya** (`deploy/install.prod.yaml`): `mlops-dashboard-config` ConfigMap’inde `ENVIRONMENT_ID: "prod2"` ve `ENVIRONMENT_NAME: "Prod2 (UAT)"`; Deployment’ta `dashboard` container’ının `limits` altındaki `memory: 512Mi` satırı `memory: 1536Mi` olur. Sonra `oc apply --dry-run=server -f deploy/install.prod.yaml && oc apply -f deploy/install.prod.yaml`.
- **Parametre dosyası** (`deploy/params.prod.env`): `ENVIRONMENT_ID=prod2`, `ENVIRONMENT_NAME=Prod2 (UAT)`, `MEMORY_LIMIT=1536Mi` satırları açılır, sonra `oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -`.

`ENVIRONMENT_ID` hiçbir uzak ortamın `id`’si olamaz.

**8.10. Yeniden başlatma ve açılış satırları.**

```sh
. /tmp/ocm/yerel.env
oc whoami --show-server
oc rollout restart deployment/mlops-dashboard -n mlops-apps
oc rollout status deployment/mlops-dashboard -n mlops-apps --timeout=5m
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps | grep -E "^.{0,30}environment "
```

Beklenen: `successfully rolled out` ve ortam başına bir satır, sır içermeden (yerel önce, sonra dosyadaki sırayla):

```text
environment prod2: kubernetes in-cluster, thanos on, litellm on, values branch UAT
environment prod: kubernetes https://api.prod.sirket.example:6443, thanos on, litellm on, values branch PROD, extra CA
environment prod3: kubernetes https://api.prod3.sirket.example:6443, thanos on, litellm off, values branch PROD3, extra CA
environment sandbox: kubernetes https://api.sandbox.sirket.example:6443, thanos on, litellm off, values branch SANDBOX, extra CA, editors only
environment dr: kubernetes https://api.dr.sirket.example:6443, thanos on, litellm on, values branch DR
```

`thanos`/`litellm` `on`, o alanın yazıldığını; `extra CA`, `<id>.ca.crt`’nin okunduğunu (örnekte `dr`’nin sertifikaları genel bir CA’dan); `editors only`, `editorsOnly: true` olduğunu gösterir. `AZURE_VALUES_REPO_URL_TEMPLATE` boşsa `values off` yazar. Bu satırlar **bağlantı denemez**. Yalnız yerel satır varsa ConfigMap bulunamamıştır (adı `mlops-dashboard-environments`, anahtarı `environments.yaml` olmalı). Pod açılmıyorsa (`CrashLoopBackOff`) `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps --previous` nedeni yazar; hata ortamın sırasını, kimliğini ve alanı adlandırır, değeri yazmaz:

| Açılış hatası | Düzeltme |
|---|---|
| `environments file /etc/mlops/environments/environments.yaml: environments[0] (prod): apiURL is required: https://host[:port] without a path, query or user name` | `apiURL` yol (`/`), sorgu ya da kullanıcı adı taşımaz: 8.3’teki `oc whoami --show-server` çıktısı aynen. |
| `… thanosURL must be an https address without a query or user name` (ya da `litellmURL`, `consoleURL`) | `https://` ile başlar; `http` kabul edilmez. |
| `unknown field "…"` / `unknown key "…": only "environments" is read` | Alan adının yazımı (yukarıdaki liste) ya da girinti. |
| `id must be 1 to 20 lower-case letters, digits or '-' (not first)` / `name must be 1 to 40 printable characters` | Kimliği ya da adı kurala uydur. |
| `id is the local environment's (ENVIRONMENT_ID)` / `id is listed twice` / `name is another environment's (ENVIRONMENT_NAME or an entry above)` | Kimlikler ve adlar tekil olmalı, yerel kimlik ve ad dahil. |
| `apiURL has the host of environment prod: its token would be sent there` (ya da `thanosURL`) | Bir satır başka bir ortamdan kopyalanmış: o kümenin kendi formundaki adres yazılır. |
| `at most 8 environments can be listed, got 9` | En çok 8 uzak ortam. |
| `valuesBranch is required while AZURE_VALUES_REPO_URL_TEMPLATE is set` | Formdaki `valuesBranch`. |
| `environment prod: the key prod.token is missing, empty or unreadable in the environments Secret (ENVIRONMENTS_SECRET_NAME)` | 8.4 ve 8.8; anahtar adı kimlikle birebir aynı olmalı. |
| `environment prod: CA bundle /etc/mlops/environment-secrets/prod.ca.crt holds no PEM certificate` | `prod.ca.crt` boş ya da PEM değil; 8.5’i yeniden yap, 8.8. |
| `environment prod: litellmURL is set, but the key prod.litellm-key is missing or empty in the environments Secret` | 8.6’daki anahtarı ekle (8.8) ya da `litellmURL`’ü sil. |
| `ENVIRONMENT_ID must be 1 to 20 lower-case letters, digits or '-' (not first), got "…"` | 8.9’daki `ENVIRONMENT_ID`. |

**8.11. Çalışırken doğrulama.** Pod açıldıktan iki üç dakika sonra (kimlikler örnektekiler):

```sh
. /tmp/ocm/yerel.env
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps --since=10m | grep -E "(prod|prod3|sandbox|dr) (cluster|pods|thanos|litellm|LiteLLM)" | tail -40
```

Beklenen: her ortam için `<id> cluster informer synced: …` ve `<id> pods informer synced: …` satırları; `error`, `HTTP 4xx`, `x509` içeren satır yok. Çalışırken görülen hatalar (her biri yalnız kendi ortamını etkiler; ortam ekranda “Sorunlu” görünür):

| Log | Anlamı | Yapılacak |
|---|---|---|
| `prod cluster watch error: … error="…Unauthorized…"` ya da `prod thanos /api/v1/query…: HTTP 401` | Token geçersiz ya da silinmiş. | Uzak kümede `mlops-dashboard-reader-token` var mı bak; 8.4, 8.6, 8.8 (yeni token yeniden başlatmadan bir iki dakikada okunur). |
| `… forbidden: User "system:serviceaccount:mlops-apps:mlops-dashboard-reader" cannot list resource …` ya da `prod thanos …: HTTP 403` | Okuyucu rol ya da `cluster-monitoring-view` bağlaması eksik. | Uzak kümede 8.4’teki `oc apply` ve 8.6. ClusterRole’e elle izin eklenmez. |
| `x509: certificate signed by unknown authority` | Uzak API ya da Thanos sertifikasının CA’sı güvenilenlerde yok. | 8.5 (şirket CA’sı dahil) ve 8.8, sonra 8.10’daki yeniden başlatma (CA açılışta okunur). |
| `x509: certificate is valid for …, not …` | Adres sertifikadaki adla aynı değil. | `apiURL`/`thanosURL` 8.3’teki çıktılarla birebir. |
| `dial tcp …: i/o timeout`, `context deadline exceeded`, `no such host`, `connection refused` | Pod uzak kümeye ulaşamıyor. | 8.7’yi o ortam için tekrarla; ağ ekibi. |
| `litellm keys: prod LiteLLM /key/list: HTTP 401` ya da `report: LiteLLM: prod LiteLLM /user/daily/activity: HTTP 401` | O ortamın LiteLLM anahtarı geçersiz. | 8.6’daki anahtar, 8.8, 8.10 (anahtar açılışta okunur). |
| `prod litellm /key/list: … x509: …` | LiteLLM sertifikasının CA’sı ne imajın sistem köklerinde ne `<id>.ca.crt`’de. | 8.5 (LiteLLM’in CA’sı dahil) ve 8.8, sonra 8.10’daki yeniden başlatma (CA açılışta okunur). CA verilemezse `litellmURL` silinir (8.9, 8.10) ve kullanıcıya bildirilir. |
| `prod cluster watcher skipping resource not served by the cluster: serving.kserve.io/v1alpha1/llminferenceservices …` | O CRD uzak kümede yok ya da sürümü farklı. | Normaldir: o kaynak bu ortamda boş görünür. CRD sonradan kurulursa yeniden başlatılır; sürüm farklıysa `*_RESOURCE` bütün ortamlar için ortaktır, kullanıcıya bildir. |
| `request to … refused: this client sends its token to … only` | Uzak API başka bir adrese yönlendiriyor; token gönderilmedi. | `apiURL` yönlendirmesiz asıl API adresi olmalı (`oc whoami --show-server`). |

**8.12. Arayüz, temizlik, token yenileme ve ortamı kaldırma.**

- **Arayüz.** Editör olarak girilir: üst çubukta **Ortam** seçimi görünür; bir ortam seçilince sayfa aynı kalır, veriler o kümeden gelir. LiteLLM sayfaları `litellmURL`’ü olan ortamda veri, olmayanda “Bu ortamda LiteLLM adresi ayarlı değil” gösterir. Yönetici ya da izleyici hesabıyla `editorsOnly` ortamın (örnekte Sandbox) listede olmadığı doğrulanır.
- **Temizlik.** Secret ve ConfigMap oluşunca yerel kopyalar silinir; uzak kümelerin yönetici oturumları kapatılır (kimlik `prod` yerine sırayla):

  ```sh
  rm -rf /tmp/ocm
  KUBECONFIG=$HOME/.kube/ocm-prod oc logout; rm -f $HOME/.kube/ocm-prod
  ```

  `deploy/environments.prod.yaml` sır taşımaz ama commit edilmez (`deploy/*.prod.*` kuralı).
- **Token yenileme.** Uzak kümede `oc delete secret mlops-dashboard-reader-token -n mlops-apps`; çalışma dizini ve kümenin dosyası yeniden oluşturulur (8.2, 8.3), sonra 8.4, 8.5 (`trust.pem` için) ve 8.6; uygulamanın kümesinde yalnız o dosyayla `oc set data secret/mlops-dashboard-environments -n mlops-apps --from-file=/tmp/ocm/secret/prod.token`. Uygulama yeni token’ı yeniden başlatmadan okur.
- **Ortamı kaldırma.** Girdisi `deploy/environments.prod.yaml`’dan silinip ConfigMap 8.9’daki gibi yeniden uygulanır; Secret’tan anahtarları çıkarılır (`oc set data secret/mlops-dashboard-environments -n mlops-apps prod.token- prod.ca.crt- prod.litellm-key-`); 8.10’daki yeniden başlatma. Uzak kümede okuyucu hesap kaldırılır: `oc delete -f deploy/remote-reader.example.yaml`. O ortamın raporu ve bağlantıları diskte (`envs/prod/`) kalır; bağlantıları `404` verir. Kimlik ileride başka bir küme için kullanılacaksa önce o ortamın bağlantıları **Paylaşım bağlantıları** sayfasından (**Ortam** sütunu) iptal edilir ([Ortamlar](docs/ortamlar.md#ortamlar)).

**Son kontrol listesi** (her madde “evet” olmalı):

- [ ] Her uzak küme için Ortam Bilgi Formu dolu; kimlikler ve adlar tekil, hiçbiri `ENVIRONMENT_ID` değil; en çok 8 ortam.
- [ ] Her uzak kümede yalnız `deploy/remote-reader.example.yaml` uygulandı; 8.6’da `list`/`watch` evet, yazma, `exec` ve Secret hayır; Thanos `HTTP 200`.
- [ ] `<id>.ca.crt` yalnız 8.5 gerektirdiyse eklendi; içinde proxy CA’sı yok; şirket CA’sını kullanıcı verdi.
- [ ] `litellmURL` yalnız LiteLLM’i `https` ile erişilebilen, sertifikası 8.5’te `trust.pem` ile (genel kökler ya da `<id>.ca.crt`) doğrulanan ve anahtarı denenmiş (`200`) ortamlarda var; anahtarı Secret’ta; LiteLLM’in CA’sı gerekiyorsa `<id>.ca.crt`’de.
- [ ] 8.7’de her ortamın API’si ve Thanos’u (ve varsa LiteLLM’i) uygulamanın ağından HTTP kodu verdi; `ocm-netcheck` pod’u silindi.
- [ ] Secret `mlops-dashboard-environments` her ortam için `<id>.token` taşıyor; hiçbir sır ekrana, sohbete ya da komut satırına yazılmadı.
- [ ] `ENVIRONMENT_ID`, `ENVIRONMENT_NAME` yazıldı; `MEMORY_LIMIT` ortam sayısına göre artırıldı.
- [ ] Açılışta ortam başına bir `environment <id>: …` satırı var; 8.11’de hata satırı yok.
- [ ] Arayüzde **Ortam** seçimi görünüyor; `editorsOnly` ortam yönetici ve izleyiciye görünmüyor.
- [ ] `/tmp/ocm` silindi, uzak kümelerden çıkış yapıldı.

### Eski Sürümden (0.0.37) Geçiş

Nesne adları aynı olduğu için aynı `oc apply` mevcut kurulumu yerinde günceller; adres (Route host) değişmez. Değişenler:

- **Giriş zorunlu olur.** `0.0.37` girişsiz açılıyordu; yeni sürümde herkes OpenShift hesabıyla girer ve yalnızca yetki dosyasındaki grupların üyeleri veri görür. Kullanıcılara önceden duyurun; `viewers` ve `editors` listelerini geçişten önce kararlaştırın.
- Pod’a bir giriş proxy’si container’ı eklenir (`2/2`); Service portu `8443` olur; Route `reencrypt` TLS ile yayınlanır; bir NetworkPolicy ve bir proxy Secret’ı (`mlops-dashboard-proxy`) oluşur.
- Eski parametre dosyanız (`params.*.env`) varsa değerleri aynen geçerlidir; yeni zorunlu parametre yoktur, ama yetki ConfigMap’i (`mlops-dashboard-access`) pod başlamadan önce var olmalıdır. Tek dosyayla kurulumda bu ConfigMap dosyanın içindedir.

Geri dönüş (eski sürüme):

```sh
git show v0.0.37:deploy/openshift.yaml > /tmp/openshift-0.0.37.yaml
oc process -f /tmp/openshift-0.0.37.yaml --param-file=deploy/params.prod.env --ignore-unknown-parameters=true \
  -p IMAGE=<registry>/monitor:0.0.37 | oc apply -f -
oc delete networkpolicy/mlops-dashboard secret/mlops-dashboard-proxy -n mlops-apps
```

Parametre dosyanız yoksa (tek dosyayla kurduysanız) Adım 4’te alınan `mlops-dashboard-yedek.yaml` uygulanır ve aynı `oc delete` çalıştırılır. Eski sürümde giriş olmadığını unutmayın.

### Bu Ortamda Denenmemiş Olanlar

Aşağıdakiler gerçek bir cluster’da denenmedi; ilk kurulumda sorun çıkarsa önce bunlara bakın. Her birinin belirtisi ve çözümü [Sorun Giderme](#7-sorun-giderme) tablosundadır.

| Konu | Neden belirsiz |
|---|---|
| OpenShift girişi (oauth-proxy), `user:info` kapsamı, proxy’nin ilettiği `X-Forwarded-Email` başlığı | Kaynak kodundan doğrulandı; cluster’ın OAuth ayarına ve proxy sürümüne bağlıdır. |
| NetworkPolicy’nin router’a izin vermesi | Ingress controller’ın yayınlanma biçimine (HostNetwork ya da değil) bağlıdır. |
| Azure DevOps, Nexus ya da LiteLLM kurum içi bir sertifika otoritesi kullanıyorsa TLS güveni | İmajda yalnızca genel kök sertifikalar vardır. |
| Thanos sorgularının (GPU, vLLM, erişilebilirlik) gerçek metrik adlarıyla sonuç vermesi | Sahte bir Thanos ile test edildi; olmayan metriğin kartı boş kalır, sayfa bozulmaz. |
| Proje depolarının ad kalıbı ve chart’ın `inputDB`/`outputDB` anahtarlarını tam bu yazımla kullanması | Ortama özgüdür. |
| CronWorkflow’ların tabloları `INPUT_*`/`OUTPUT_*` ortam değişkenleriyle ve düz değer olarak taşıması | Ortama özgüdür; değerler parametreyle (`{{…}}`) veriliyorsa tablo gösterilmez. |
| Olmayan bir dalın Azure DevOps’ta `404` döndürmesi (“bu ortamda yok”) | Azure DevOps Services için belgelenen davranış; kurum içi sunucuda denenmedi. Başka bir kod dönerse ortam “okunamadı” görünür. |
| Batch metrikleri (`mlops_batch_*`) ve profil başına GPU sorguları | Sahte bir Thanos ile test edildi. |
| Nexus’un `HEAD` isteğini “Last downloaded” sayıp saymadığı | Nexus’a bağlıdır; [Nexus Image Kontrolü](#nexus-image-kontrolü)’ndeki adımlarla denenir. |
| İmajın kurum içi tarayıcıdan (Trivy vb.) geçmesi | Burada imaj taraması yapılmadı. |

## OpenShift Kurulumu

İki yol vardır; ikisi de aynı nesneleri kurar.

| Yol | Ne zaman | Dosya |
|---|---|---|
| **Tek dosyayla** | Tek ortam, hızlı kurulum: bir YAML doldurulur ve uygulanır. | `deploy/install.example.yaml` |
| **Parametreli** | Birden çok ortam ya da farklı namespace/ad: OpenShift Template ve ortam başına parametre dosyası. | `deploy/openshift.yaml`, `deploy/params.example.env`, `deploy/access.example.yaml` |

Komutlardaki `mlops-apps` ve `mlops-dashboard` adları varsayılan namespace ve uygulama adıdır.

### Tek Dosyayla Kurulum

```sh
cp deploy/install.example.yaml deploy/install.prod.yaml
```

Dosyada `DEĞİŞTİR` yazan satırlar doldurulur:

| Satır | Ne yazılır |
|---|---|
| `AZURE_TOKEN`, `LITELLM_MASTER_KEY` | Azure Repos PAT’i ve LiteLLM anahtarı. LiteLLM yoksa satır silinir ve `LITELLM_URL` boş bırakılır. |
| `viewers`, `managers`, `editors` | OpenShift grup adları (`oc get groups`); her grup satırı işaretlidir. Herkes için `- "*"`. Ayrıntı: [yetki dosyası](#3-yetki-dosyası). |
| `OPENSHIFT_CONSOLE_URL` | Console adresi, `https://` ile. |
| `AZURE_REPO_URL`, `AZURE_PROJECTS_PATH` | Proje listesinin deposu ve dosya yolu. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | Nexus manifest adresi; `{namespace}` ve `{imageId}` aynen kalır. |
| `LITELLM_URL`, `THANOS_URL` | Ortamdaki adresler; kullanılmayan boş bırakılır. |
| `AZURE_VALUES_REPO_URL_TEMPLATE` | Proje depolarının adresi; depo adı namespace ile aynıysa `{namespace}`, proje anahtarıyla aynıysa `{project}`; kurum içi sunucuda `https://git.example.com/DefaultCollection/PROJECT/_git/{namespace}`. Ekip ve ortamlar istenmiyorsa boş bırakılır. |
| `AZURE_VALUES_OTHER_BRANCHES` | Diğer ortamların dalları (örnekte `PROD,PROD2`); yalnızca bu ortam okunacaksa boş bırakılır. `AZURE_VALUES_BRANCH` (işaretsiz, varsayılan `main`) bu ortamın dalıdır; farklıysa o da değişir. |
| `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES` | Tam GPU’nun ekrandaki adı (örnekte `GH200`) ve gösterilen MIG profilleri (örnekte `1g.20gb,2g.20gb,4g.40gb`). Varsayılan için `GPU` ve boş yazılır. |
| `AZURE_SCREENS_PATH` | Ortak ekran dosyasının depodaki yolu; yönetici sayfalarını herkes için düzenlemek de bununla olur. İstenmiyorsa boş bırakılır. |
| `session_secret` | 32 karakterlik rastgele değer: `openssl rand -hex 16`. Değiştirilmezse giriş proxy’si başlamaz. |
| `image` | Kapalı ağda kurum içi registry’den, `@sha256` digest ile. |

```sh
oc apply -f deploy/install.prod.yaml          # cluster-admin ile
oc rollout status deployment/mlops-dashboard -n mlops-apps
oc get route mlops-dashboard -n mlops-apps -o jsonpath='{.spec.host}{"\n"}'
```

Doldurulmuş dosya sır içerir; `deploy/*.prod.*` adları `.gitignore` içindedir. Yetkiyi ya da bir ayarı sonradan değiştirmek için dosya düzenlenir ve aynı `oc apply` yeniden çalıştırılır: yetki listeleri pod yeniden başlamadan bir iki dakikada geçerli olur; diğer ayarlar için `oc rollout restart deployment/mlops-dashboard -n mlops-apps` gerekir. [Doğrulama](#6-doğrulama) ve [sorun giderme](#7-sorun-giderme) aşağıdadır.

`deploy/install.example.yaml`, Template’ten üretilir (`UPDATE=1 go test ./deploy/`) ve bir test ikisinin aynı kaldığını denetler.

### Parametreli Kurulum

Template ortam başına bir parametre dosyasıyla işlenir; adımlar aşağıdadır.

### Sürümler

| İmaj | Template ile uyum |
|---|---|
| `0.0.55-console` | Bu Template; **geçici** derleme, `0.0.55` ve yalnız metrik ortamlar. Uzak bir ortamda `apiURL` boş bırakılabilir, o zaman `thanosURL` zorunludur: Kubernetes API’sine (`6443`) henüz izin verilmemiş, ama Thanos ve LiteLLM Route’larına (`443`) ulaşılabilen bir küme için ([Adım 8](#adım-8-ortam-ekleme-i̇steğe-bağlı), “Yalnız metrik ortam”). Böyle bir ortamda Kubernetes istemcisi hiç kurulmaz; yönetici metrikleri, özel metrikler, dönem raporu ve LiteLLM çalışır; küme kartları, MLOps listeleri ve ölçek geçmişi gösterilmez. Template değişmedi, yalnız imaj. `0.0.55`’in okuyamayacağı hiçbir şey kaydetmez (`pages.json`, `mail.json`, `envs/<id>/shares.json`, `report.json` aynı biçimde). **Geri dönüş:** `6443` açılınca imaj `0.0.55` yapılır ve ortamın girdisine `apiURL` eklenir (ikisi birlikte: `apiURL`’siz bir girdiyle `0.0.55` açılmaz). Çok mimarili (amd64, arm64) imajın digest’i: `sha256:032f185a621c042a0bde09d30391c02dff03a408cf64cf6e506ff9c72d2adfea` |
| `0.0.55` | Bu Template. İki yeni hazır e-posta şablonu, ikisi de geniş (960 piksel) ([E-Posta Raporları](docs/eposta.md#e-posta-raporları)): **Batch Ve LiteLLM Karşılaştırma** (gönderimin ortamı solda, varsayılan ortam sağda: satır ve LiteLLM harcaması toplamları, günlük grafikler ve ilk 5 listeler yan yana; Prod’da kurulan gönderim Prod ile Prod2’yi karşılaştırır, varsayılan ortamda kurulamaz) ve MLOps ekibi için **Haftalık Ekip Özeti** (tek e-postada toplamlar, günlük grafikler, batch sağlığı, modeller, GPU, sorunlar ve yanıt süreleri); ikisinin de önerilen gönderimi her pazartesi 09:00. Şablon bölümü artık **varsayılan ortamı** seçebilir (`"environment": "@default"`; editörde “Varsayılan ortam (<ad>)”): gönderim hangi ortamda olursa olsun yapılandırmadaki varsayılan ortamın verisi. Template değişmedi, yalnız imaj. **Geri dönüş:** `@default` taşıyan bir şablonu ya da yeni hazır şablonlardan birine gönderimi olan `mail.json`’u 0.0.54 tanımaz ve kenara alır (`mail.json.bad-<unix zamanı>`; e-posta ayarları boş başlar, zamanlı gönderimler durur); 0.0.55’e yeniden geçişte, arada 0.0.54’te e-posta ayarı kaydedilmediyse kendiliğinden geri yüklenir. 0.0.54’te bu iki kimlikte kaydedilmiş özel bir şablon 0.0.55’te `<kimlik>-ozel` adına, gönderimleriyle birlikte taşınır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:0ec25b179ed518b7f4507e21bdda9a1ac2ea70e68019264f0a909ad94340328c` |
| `0.0.54` | Bu Template ile çalışır. Beş yeni hazır e-posta şablonu ([E-Posta Raporları](docs/eposta.md#e-posta-raporları)): yöneticiler için **Haftalık Yönetim Özeti** (yalnız harcama ve üretim; önerilen gönderim her cuma 17:30) ve MLOps ekibi için dünü anlatan dört günlük rapor (**Günlük Platform Durumu**, **Günlük Batch Raporu**, **Günlük LLM (vLLM) Raporu**, **Günlük Maliyet Ve Kapasite**; önerilen gönderim her gün 08:30). Yeni gönderimde şablon seçilince sıklık, gün ve saat önerisiyle dolar; şablon listesi her hazır şablonun amacını gösterir. Template değişmedi, yalnız imaj. **Geri dönüş:** yeni bir hazır şablona gönderim taşıyan `mail.json`’u 0.0.53 tanımaz (şablon bulunamadı) ve kenara alır (`mail.json.bad-<unix zamanı>`; e-posta ayarları boş başlar, zamanlı gönderimler durur); 0.0.54’e yeniden geçişte, arada 0.0.53’te e-posta ayarı kaydedilmediyse kendiliğinden geri yüklenir. 0.0.53’te yeni hazır şablonlardan biriyle aynı kimlikte kaydedilmiş özel bir şablon (ör. `gunluk-batch`) 0.0.54’te `<kimlik>-ozel` adına, gönderimleriyle birlikte taşınır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:645b1b0677adc9ec7c51297b586c478ecbb0aaa46af7bc6b50b5e949ec299411` |
| `0.0.53` | Bu Template ile çalışır. Ortamlar ([Ortamlar](docs/ortamlar.md#ortamlar)): uygulama kendi kümesinin yanında prod, sandbox gibi uzak kümeleri, oradaki bir okuyucu ServiceAccount’un token’ıyla salt okunur izler; üst çubukta **Ortam** seçici (birden çok ortam varsa); dashboard, dönem raporu, paylaşım bağlantısı ve e-posta gönderimi ortam bazlıdır. Kısa e-posta: bölümler yarım genişlikte yan yana durabilir, art arda gelen toplam kutuları tek blokta birleşir; hazır şablonlar kısaldı. **Template yeniden uygulanmalıdır:** yeni parametreler (`ENVIRONMENT_ID`, `ENVIRONMENT_NAME`, `ENVIRONMENTS_SECRET_NAME`) ve ortam listesi ile token’lar için isteğe bağlı, salt okunur bağlamalar; uzak ortam eklemek için [Adım 8](#adım-8-ortam-ekleme-i̇steğe-bağlı). Ortam listesi yoksa 0.0.52 gibi yalnız kendi kümesini okur. **Geri dönüş:** `pages.json` ve kök `report.json` 0.0.52’nin (ve 0.0.51’in) okuduğu biçimde kalır; uzak ortamların verisi ve bağlantıları `envs/<id>/` altındadır ve 0.0.52 onu okumaz: 0.0.52’ye dönüşte varsayılan ortamın sayfaları, yayınları ve bağlantıları çalışır, diğer ortamların bağlantıları `404` verir. Başka bir ortama gönderim ya da **Yarım** genişlikli bölüm (`width`) içeren `mail.json`’u 0.0.52 kenara alır (`mail.json.bad-<unix zamanı>`; e-posta ayarları boş başlar, zamanlı gönderimler durur); 0.0.53’e yeniden geçişte, arada 0.0.52’de e-posta ayarı kaydedilmediyse kendiliğinden geri yüklenir ([E-Posta Raporları](docs/eposta.md#e-posta-raporları)). Çok mimarili (amd64, arm64) imajın digest’i: `sha256:8bf99df92c717cbe67f8ae6ae073236935cfda2be859a69046750bba1c368d27` |
| `0.0.52` | Bu Template ile çalışır (ortam yoktur). Zamanlanmış e-posta raporları ([E-Posta Raporları](docs/eposta.md#e-posta-raporları)): editör MLOps görünümünde şablon tasarlar, günlük ya da haftalık gönderim kurar; üç hazır şablon (haftalık Batch, LLM, LiteLLM). `MAIL_ENABLED` açılmadıkça kapalıdır. **Geri dönüş:** şablonlar ve gönderimler ayrı bir dosyadadır (`mail.json`); `pages.json` 0.0.51’in okuduğu biçimde kalır (kartlarda kaydedilen grafik seçimleri de 0.0.51’in bildiği `view` ve `metric` seçenek adlarıyla saklanır), bu yüzden 0.0.51’e dönüşte sayfalar, yayınlar ve paylaşım bağlantıları korunur. 0.0.51 `mail.json`’u okumaz; `MAIL_ENABLED` kapalıyken 0.0.52 de ona dokunmaz. Dosya diskte kalır ve e-posta açık bir 0.0.52’ye geçince kullanılır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:a82f846eb7cbda40ca47fed53ac2c7660c1fb99d21251f199b51d1ed8c367348` |
| `0.0.51` | Bu Template ile çalışır (e-posta raporu yoktur; `MAIL_*`, `SMTP_*` anahtarlarını okumaz). Ekran düzenlerken seçilen genişlik (“Yarım”, “Küçük”) artık uygulanır: tek kalan yarım kart tam satıra yayılmaz, küçük kartlar en az dört sütunlu satırda durur; Öne Çıkanlar kutunun genişliğine uyar. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:d3bd00b980f9854feb4106d2b865afcac339792e8c36efb696f91b727af770a3` |
| `0.0.50` | Bu Template ile çalışır. Dönem raporunda “Tahmin edilen satır” artık birikmiş sayacın günlük seviye farkından hesaplanır (seyrek çalışan batch işlerinde günlük `increase()` eksik sayıyordu); namespace biçiminde olmayan `model_name` değerleri de sayılır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:99529232969706933ac079f1e4e2d60899e1dbc5b038f36339d1d93d757beb49` |
| `0.0.49` | Bu Template ile çalışır (batch satırlarını eksik sayar). Paylaşım bağlantısı birden çok sayfa gösterebilir ve `<APP_NAME>-share` Secret’ı (bir kez elle oluşturulur) varsa sonradan yeniden gösterilebilir; `EMBED_ALLOWED_ORIGINS` alt alan adı için `*.` kabul eder. **Geri dönüş:** 0.0.49 `pages.json`’a yeni alanlar yazar; 0.0.48 bunları tanımaz, dosyayı geçersiz sayıp `pages.json.bad-<unix zamanı>` adıyla kenara alır ve bütün sayfalar, yayınlar ve bağlantılar boş başlar. Dosya silinmez: geri dönüşten sonra rapor diskindeki `pages.json.bad-<unix zamanı>` yeniden `pages.json` yapılarak geri yüklenir; 0.0.48 yeni alanları yine reddedeceği için bu, 0.0.49’a yeniden geçince yapılır. Bunu istemeyen 0.0.49’da kalır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:0618bb5661bcae6bff2fe1964bf39d3d0283b8c8cb4ac5372d2c1f7ec0e3a7c6` |
| `0.0.48` | Bu Template ile çalışır (çok sayfalı bağlantı ve bağlantıyı yeniden gösterme yoktur). Editör, bir yönetici sayfası ya da yayındaki yönetici ekranı için girişsiz açılan, süreli ya da süresiz paylaşım bağlantısı oluşturur ve Power BI panosuna web içeriği kutucuğu olarak koyabilir (`SHARE_LINKS`, `EMBED_ALLOWED_ORIGINS`, varsayılan açık ama bağlantı oluşturulana kadar girişsiz açılan bir şey yok; bağlantı `/share#<anahtar>`, anahtar hiçbir istek yolunda yer almaz; oauth-proxy’ye üç `--skip-auth-regex` satırı ve `--request-logging=false`). Tüm bağlantılar MLOps görünümündeki **Paylaşım bağlantıları** sayfasında listelenir ve iptal edilir. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:67394b85d606ce0875712b3947cd4ae41180cb0efa70f75ae676c61056a072cb` |
| `0.0.47` | Bu Template ile çalışır (paylaşım bağlantısı yoktur; `SHARE_LINKS`’i okumaz). Editör kişisel ekranını doğrudan yayınlar (rollere ya da OpenShift gruplarına; `pages.json`); yeni sürümü açılamayıp eski sürümü hizmet veren modeller “Eski sürüm çalışıyor” olarak gösterilir; `values.yaml`’da açık dağıtımı olmayan projeler hata yerine “Dağıtım kapalı” görünür; telefonda üst bar düzeltildi. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:3eeaecea7fc0563a26e2bb1cee41ed188ba58bfda6334cb14d7e41dea362b80b` |
| `0.0.46` | Bu Template ile çalışır. İndirme düzeltmesi: dosya blob adresiyle iner (büyük PDF’ler de), hazır olunca pencere açık kalır ve dosya bağlantısı gösterilir; tarayıcı otomatik indirmeyi bekletirse bağlantıya tıklamak yeter. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:71974a88d90dae9d134a03a8d2547b712875316fd55ae8d4369ba8e4823d200f` |
| `0.0.45` | Bu Template ile çalışır. Üç rol (`editors`, `managers`, `viewers`); editör yönetici sayfalarını doğrudan düzenler ve hangi rolün hangi sayfayı göreceğini seçer (`pages.json`, uygulamanın kendi diskinde; uygulamanın ilk ve tek gelen yazma isteği, yalnızca editörden `/api/pages`’e); sadeleştirilmiş beş yönetici sayfası; indirmede PDF ve PNG için tek dosya ya da konu başına ayrı dosya. Yetki dosyasına `managers:` eklenecekse önce imaj güncellenmelidir (eski imaj bu listeyi tanımaz ve açılmaz). Çok mimarili (amd64, arm64) imajın digest’i: `sha256:bf3e3134f6f22167d4ebe5a710fb0afee01c01a33c57d3ac66a7beebddf6f59a` |
| `0.0.44` | Bu Template ile çalışır (`managers:` listesi olmadan). Dışa aktarma konu başlıklı ve sayfalı: Özet, Dil Modelleri, Batch Modeller, LiteLLM Harcaması, GPU ve Kapasite, Genel Durum; PDF’te her konu yeni sayfada (yatay A4, başlık ve sayfa numarasıyla, kutular bölünmeden), PNG’de konu başına bir görsel. Dönemde verisi olmayan bir metrik 0 ve “bu dönemde veri yok” olarak gösterilir. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:67868ab0530007d60a14203803f6852d239c7193f669a36197e79b935b60195a` |
| `0.0.43` | Bu Template ile çalışır. Dönemler bugünü de kapsar (önceki dönem geçen süreye ölçeklenerek karşılaştırılır); sayılar “bin, milyon, milyar” diye yazılır; dönem seçici kapsadığı tarihlerle bir blokta; yönetici özeti “Dönemsel Rapor” ve “Genel Durum” bölümlerine ayrıldı; açık sorunlar üst barda turuncu bir butonda (üzerine gelince özet, tıklayınca liste). Çok mimarili (amd64, arm64) imajın digest’i: `sha256:d194c5b352de5386dfcb66c082e8854476530fa2b23dfb97edae253049135c3a` |
| `0.0.42` | Bu Template ile çalışır. Sayılar (istek, token, satır, harcama) zaman içinde sütun grafikle, seviyeler (GPU kullanımı) çizgiyle gösterilir. `GPU_FULL_NAME` varsayılanı `GH200`, `GPU_SHOWN_PROFILES` varsayılanı `1g.20gb,2g.20gb,4g.40gb`. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:18da84378df3e1c03306ac2e70b0216caed2e0f985f8dd9a0fb782171d862502` |
| `0.0.41` | Bu Template ile çalışır (çizgi grafikler). Dönem raporu (haftalık, iki haftalık, aylık, yıllık; batch satırı, LLM isteği ve token, LiteLLM harcaması, GPU kullanımı), Öne Çıkanlar, sayfaların görsel ve PDF olarak indirilmesi. Template rapor için bir PVC (`<APP_NAME>-report`, varsayılan `10Gi`) oluşturur ve Deployment’ı `Recreate` ile günceller; yeni anahtarlar (`REPORT_TIMEZONE`, `REPORT_DATA_DIR`) isteğe bağlıdır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:829ad04d9064564e493aadd980e108403f7386323ece3bc946fc46a35cdc568e` |
| `0.0.40` | Bu Template ile çalışır (dönem raporunu göstermez, yeni anahtarları okumaz). Batch tabloları CronWorkflow spec’inden; ekip ve ortamlar `values.yaml` dallarından; batch metrikleri, GPU profilleri, gruplu ekranlar. Yeni anahtarlar (`AZURE_VALUES_OTHER_BRANCHES`, `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES`) isteğe bağlıdır; zorunlu `REGISTRY_CHECK_METHOD` 0.0.39’dan beri vardır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:f4c948352e95f5dc2bb4d21c7cfec31d4e4cb1ee21a09b28e9b61b0ddf973caa` |
| `0.0.39` | Bu Template ile çalışır (yeni anahtarları okumaz). Yetki, yetki dosyasındaki OpenShift gruplarıyla. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:dc7a85a5800ff525a604a2b7719af86ef371685afb96095cdce1d31522e2d816` |
| `0.0.38` ve öncesi | Bu Template ile çalışmaz: pod hazır olmaz. Bu bilerek böyledir; eski imaj yetki dosyasını tanımaz ve herkese açık kalırdı. |

### 1. Proje

```sh
oc new-project mlops-apps            # varsa: oc project mlops-apps
```

### 2. Secret

Azure Repos PAT’i ve LiteLLM anahtarı bir Secret’tan okunur. Template bu Secret’ı oluşturmaz.

```sh
oc create secret generic mlops-dashboard-secrets -n mlops-apps \
  --from-literal=AZURE_TOKEN=<AZURE_PAT> \
  --from-literal=LITELLM_MASTER_KEY=<LITELLM_ANAHTARI>
```

LiteLLM kullanılmayacaksa `LITELLM_URL` boş bırakılır ve ikinci satır yazılmaz. LiteLLM’in kendi Secret’ı kullanılacaksa `LITELLM_SECRET_NAME` ve `LITELLM_SECRET_KEY` parametreleri ona göre verilir.

Paylaşım bağlantılarının anahtarı (isteğe bağlı; yoksa bir bağlantı yalnızca oluşturulurken bir kez gösterilir) ayrı bir Secret’tadır. Template bunu da oluşturmaz; bir kez oluşturulur ve hiçbir yeniden kurulum onu değiştirmez ([Paylaşım Bağlantısı Ve Power BI](docs/paylasim.md#paylaşım-bağlantısı-ve-power-bi)):

```sh
oc create secret generic mlops-dashboard-share -n mlops-apps --from-literal=key="$(openssl rand -base64 32)"
```

### 3. Yetki Dosyası

```sh
cp deploy/access.example.yaml deploy/access.prod.yaml
oc get groups                        # cluster'daki gruplar
```

Dosyadaki listeler OpenShift grup adlarıyla doldurulur (`managers` isteğe bağlıdır):

```yaml
data:
  access.yaml: |
    # Uygulamayı açabilir ve yalnızca Yönetici görünümünü görür.
    viewers:
      - risk-ekibi

    # Viewers ile aynı veriyi görür; menüde editörlerin yöneticilere açtığı sayfalar listelenir.
    managers:
      - yonetim

    # Ayrıca MLOps görünümünü ve LiteLLM sayfalarını görür; ekran oluşturur, yönetici sayfalarını düzenler.
    editors:
      - mlops-team
```

```sh
oc apply -f deploy/access.prod.yaml
```

| Rol | Ne görür |
|---|---|
| viewer | Yalnızca Yönetici görünümü: editörlerin İzleyici rolüne açtığı yönetici sayfaları ve yöneticiler için hazırlanmış ortak ekranlar. |
| yönetici (`managers`) | Viewer ile aynı veri; menüde editörlerin Yönetici rolüne açtığı sayfalar. |
| editör | Her şey: MLOps görünümü, LiteLLM sayfaları, bütün yönetici sayfaları. Ekran oluşturur; yönetici sayfalarını düzenler ve kimin göreceğini seçer. |

Sık kullanılan düzenler:

| İstenen | `viewers` | `editors` |
|---|---|---|
| Belirli ekipler görsün, MLOps ekibi düzenlesin | `- yonetim`<br>`- risk-ekibi` | `- mlops-team` |
| Giriş yapabilen herkes yönetici ekranlarını görsün | `- "*"` | `- mlops-team` |
| İki ekip editör olsun | `- yonetim` | `- mlops-team`<br>`- platform-team` |
| Yalnızca editörler girsin | `[]` | `- mlops-team` |
| Giriş yapan herkes her şeyi görsün | `- "*"` | `- "*"` |

Kurallar:

- Grup adı OpenShift’teki adla birebir aynı yazılır (büyük/küçük harf dahil). Boşluk ya da virgül içeren ad tırnak içinde yazılabilir. Dizinden (LDAP/AD) eşitlenen gruplar da kullanılır.
- `*`, giriş yapabilen her OpenShift kullanıcısı demektir (tüm kimlik sağlayıcıların kullanıcıları ve `kube:admin` dahil) ve grup adlarıyla aynı listede yazılamaz. `system:authenticated` gibi sanal gruplar da aynı anlama gelir.
- Kullanıcı, girdiği listelerin en yükseğindeki rolü alır: `editors` > `managers` > `viewers`. Kimsenin iki listeye yazılması gerekmez. Boş liste (`[]`) kimseye izin vermez; `managers` hiç yazılmazsa kimse yönetici değildir.
- Yönetici ile viewer arasındaki fark yalnızca menüdeki sayfalardır, veri değil ([sayfa görünürlüğü](docs/ozellikler.md#yönetici-görünümü)).
- Hiçbir listede olmayan kullanıcı giriş yapabilir ama “Bu uygulamayı görme yetkiniz yok” sayfasını görür ve hiçbir veri almaz.
- Dosyada `viewers`, `managers` ve `editors` (küçük harfle) dışında anahtar ve `---` ile ayrılmış ikinci bir bölüm olamaz; yanlış yazılan anahtar hata verir, sessizce boş liste olmaz. `yes`, `no`, `on` ya da yalnızca rakamdan oluşan bir grup adı tırnak içinde yazılır.
- Bu ConfigMap’i değiştirebilen, yetkiyi de değiştirebilir: namespace’te `edit` yetkisini ve ConfigMap yazabilen otomasyon hesaplarını dar tutun. Her değişiklik pod loguna yazılır (`access: policy changed`).

**Sonradan değiştirmek:** dosya düzenlenir ve `oc apply -f deploy/access.prod.yaml` yeniden çalıştırılır. Değişiklik bir iki dakika içinde, pod yeniden başlamadan geçerli olur (ConfigMap’in pod’a ulaşması bir dakika kadar sürer, uygulama dosyayı 30 saniyede bir okur). Dosya bozuksa son geçerli hâli kullanılmaya devam eder ve hata pod loguna yazılır. Bir gruba kullanıcı eklemek ya da çıkarmak için hiçbir şey uygulamak gerekmez; değişiklik en geç bir dakikada yansır.

Grup yoksa oluşturmak için:

```sh
oc adm groups new mlops-team
oc adm groups add-users mlops-team <kullanici1> <kullanici2>
```

### 4. Parametre Dosyası

```sh
cp deploy/params.example.env deploy/params.prod.env
```

Dosyanın “ZORUNLU” bölümündeki dört değer ortama göre değiştirilir; diğerleri varsayılanla çalışır ve dosyada açıklamalarıyla durur.

| Parametre | Örnek | Açıklama |
|---|---|---|
| `OPENSHIFT_CONSOLE_URL` | `https://console-openshift-console.apps.CLUSTER.DOMAIN` | Kaynak bağlantılarının açıldığı console adresi. |
| `AZURE_REPO_URL` | `https://dev.azure.com/ORG/PROJECT/_git/REPOSITORY` | Proje listesinin durduğu depo. |
| `AZURE_PROJECTS_PATH` | `/path/to/project.json` | Depodaki proje JSON’unun yolu. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | `https://nexus.example.com/.../app-{namespace}/manifests/{imageId}` | Nexus manifest adresi şablonu. |

Sık değiştirilen diğerleri:

| Parametre | Varsayılan | Açıklama |
|---|---|---|
| `IMAGE` | `mustafa12/monitor:0.0.55-console` | Kapalı ağda kurum içi registry’den, `@sha256` digest ile verin. |
| `ROUTE_HOST` | (boş) | Route adresi; boşsa OpenShift üretir. |
| `THANOS_URL` | `https://thanos-querier.openshift-monitoring.svc:9091` | Boşsa ölçek geçmişi, yönetici metrikleri ve vLLM metrikleri kapalıdır. |
| `LITELLM_URL` | `http://litellm:4000` | Boşsa LiteLLM sayfaları kapalıdır. |
| `ACCESS_CONFIGMAP` | `mlops-dashboard-access` | Yetki dosyasını taşıyan ConfigMap’in adı (3. adımdaki dosyadaki adla aynı). |
| `AZURE_VALUES_REPO_URL_TEMPLATE` | (boş) | Proje depoları (`…/_git/{namespace}`); projelerin ekibi ve ortamları. Boşsa kapalıdır. |
| `AZURE_VALUES_BRANCH` | `main` | Bu cluster’ın ortamının dalı (ör. `UAT`). |
| `AZURE_VALUES_OTHER_BRANCHES` | (boş) | Diğer ortamların dalları, virgülle (ör. `PROD,PROD2`). |
| `GPU_FULL_NAME` | `GH200` | Tam GPU’nun ekrandaki adı. |
| `GPU_SHOWN_PROFILES` | `1g.20gb,2g.20gb,4g.40gb` | Gösterilen MIG profilleri; boşsa hepsi. |
| `BATCH_METRICS_NAMESPACE` | (boş) | Batch metrik exporter’ının namespace’i; verilirse yalnızca oradaki seriler okunur. |
| `REPORT_TIMEZONE` | `Europe/Istanbul` | Dönem raporunun günlerini sayan saat dilimi; boşsa UTC. |
| `REPORT_STORAGE_SIZE` | `10Gi` | Dönem raporunun diskinin (`<APP_NAME>-report` PVC) boyutu. Gerekli, çünkü aylık rakamlar pod yeniden başlasa da kalmalıdır; Template diski her kurulumda oluşturur. Dosya en çok 16 MiB’tır, olağan boyutu çok daha küçüktür; 10Gi, kurumun storage class’larının verdiği olağan en küçük boyuttur ve bol pay bırakır. |
| `REPLICAS` | `1` | 1 kalmalı: dönem raporunun diski (`ReadWriteOnce`) tek pod’a bağlanır. |
| `AZURE_SCREENS_PATH` | (boş) | Ortak ekran dosyası; boşsa ortak ekranlar kapalıdır. |
| `CUSTOM_METRICS` | `off` | `on` ise ekran dosyasındaki özel metrikler çalışır. |
| `MANAGER_SHOW_PROBLEMS` | `on` | `off` ise Yönetici görünümünde sorunlar (liste, sayı, rozet) gösterilmez. |
| `SHARE_LINKS` | `on` | Editörler girişsiz açılan paylaşım bağlantısı oluşturabilir; `off` kapatır ([Paylaşım Bağlantısı Ve Power BI](docs/paylasim.md#paylaşım-bağlantısı-ve-power-bi)). |
| `SHARE_SECRET_NAME` | `mlops-dashboard-share` | Paylaşım bağlantılarının anahtarını (`SHARE_LINK_KEY`, `key` alanı, en az 32 karakter) tutan Secret; editör bağlantıyı yeniden görebilir. Template oluşturmaz, bir kez elle oluşturulur ([Paylaşım Bağlantısı Ve Power BI](docs/paylasim.md#paylaşım-bağlantısı-ve-power-bi)); yoksa bağlantı bir kez gösterilir. `APP_NAME` değişirse bu da verilir. |
| `EMBED_ALLOWED_ORIGINS` | `https://app.powerbi.com` | Paylaşım sayfasını çerçeveleyebilecek siteler; boşsa hiçbiri. |
| `SESSION_DURATION` | `8h0m0s` | Oturum süresi. |
| `COOKIE_SECRET` | her `oc process`’te üretilir | Sabit verilirse yeniden kurulumda oturumlar korunur. |
| `OAUTH_PROXY_IMAGE` | cluster’ın `openshift/oauth-proxy:v4.4` ImageStream’i | Mirror varsa digest ile sabitleyin. |

Parametrelerin tamamı: `oc process --parameters -f deploy/openshift.yaml`.

### 5. Uygulama

Template cluster kapsamlı nesneler (ClusterRole, ClusterRoleBinding) içerdiği için **cluster-admin** ile uygulanır.

```sh
# Önce ne oluşacağına bakın (cluster'a dokunmaz)
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply --dry-run=client -f -

# Uygulayın
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -
```

Oluşan nesneler: ConfigMap, Secret (oturum çerezi anahtarı), ServiceAccount, ClusterRole ve iki ClusterRoleBinding, Deployment (uygulama + oauth-proxy), Service, Route, NetworkPolicy.

### 6. Doğrulama

```sh
oc rollout status deployment/mlops-dashboard -n mlops-apps
oc get pods -n mlops-apps -l app.kubernetes.io/name=mlops-dashboard     # 2/2 Running beklenir
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps | grep "access:"   # okunan yetki listeleri
oc get route mlops-dashboard -n mlops-apps -o jsonpath='{.spec.host}{"\n"}'
```

Adres tarayıcıda açılır; OpenShift giriş ekranı gelir. Editör üst barda “MLOps | Yönetici” anahtarını görür; viewer doğrudan Yönetici özetine düşer ve anahtarı görmez; iki listede de olmayan kullanıcı yetki uyarısını görür.

### 7. Sorun Giderme

| Belirti | Bakılacak yer |
|---|---|
| Pod `ContainerCreating`’de kalıyor | Yetki ConfigMap’i yok: `oc get cm mlops-dashboard-access -n mlops-apps` (3. adım). |
| Pod `1/2` kalıyor ya da yeniden başlıyor | `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps`: eksik ayarlar ve bozuk yetki dosyası açılışta tek satırda yazılır. İmaj `0.0.38` ya da daha eskiyse pod hazır olmaz. |
| “Bu uygulamayı görme yetkiniz yok” | Kullanıcı listelerdeki gruplardan hiçbirinde değil: `oc get groups`, `oc get cm mlops-dashboard-access -n mlops-apps -o yaml`. Grup adı birebir aynı yazılmalı. Üyelik en geç 1 dakikada yansır. |
| Editör yalnızca Yönetici görünümünü görüyor | Grubu `editors` listesinde mi; `oc logs ... -c dashboard \| grep "access:"`. Loglarda “token does not belong to the signed-in user” varsa proxy’nin `X-Forwarded-Email` başlığı beklenenden farklıdır; proxy sürümünü bildirin. |
| “Oturumunuz yenilenmeli” | OpenShift token’ının süresi dolmuş ya da oturum eski sürümde açılmış; “Yeniden giriş yap” yeterlidir. |
| Giriş “invalid_scope” hatası veriyor | Cluster `user:info` kapsamını tek başına kabul etmiyor: `OAUTH_SCOPE=user:info user:check-access` parametresiyle yeniden uygulayın. Daha geniş bir kapsam (`user:full`) yazmayın. |
| Bütün image kontrolleri “Hata” (`unexpected HTTP status 405` ya da `400`) | Nexus `HEAD` isteğine yanıt vermiyor: `REGISTRY_CHECK_METHOD=GET` ile yeniden uygulayın. `GET`, Nexus’ta imajın “son indirilme” zamanını güncelleyebilir. |
| Bütün image kontrolleri “Hata” (`unexpected HTTP status 302` ya da `301`) | Nexus adresi bir giriş sayfasına ya da başka bir adrese yönlendiriyor; yönlendirme izlenmez. `NEXUS_MANIFEST_URL_TEMPLATE` doğrudan manifesti veren adres olmalıdır (`curl -sI <adres>` `200` ya da `404` dönmeli). |
| Giriş ekranı gelmiyor, proxy başlamıyor | `oc logs deploy/mlops-dashboard -c oauth-proxy -n mlops-apps`; `oc get istag -n openshift oauth-proxy:v4.4` ile imajın varlığı. |
| “Thanos” kaynağı sorunlu | `oc get clusterrolebinding mlops-dashboard-mlops-apps-monitoring-view`. |
| Batch sayfasında tablolar görünmüyor | İş “tablosu belirsiz” diye işaretliyse spec kesin değildir: `entrypoint` yok ya da çözülmüyor, iki template aynı adı taşıyor, iş `templateRef`/`workflowTemplateRef` ile başka bir nesnedeki template’i çalıştırıyor, ulaşılan birden çok container `INPUT_*`/`OUTPUT_*` taşıyor, bir `onExit` ya da `hooks` kaydı bu değişkenleri taşıyan bir container’a ulaşıyor ya da spec dışına çıkıyor, `templateDefaults` taşıyor ya da bir `podSpecPatch` container’a `env`/`envFrom` veriyor veya `{{` içeriyor. Tablo görünüyor ama sunucu ya da tablo boşsa değer alanının biçiminde değildir (bağlantı dizesi gibi) ([kural](docs/ozellikler.md#mlops-görünümü)). Değilse tablolar CronWorkflow’dan okunur: `oc get cronworkflow <ad> -n <namespace> -o yaml` çıktısında işi çalıştıran container’da `INPUT_*` / `OUTPUT_*` ortam değişkenleri düz `value:` ile yazılmış olmalıdır. `valueFrom` ya da `{{…}}` parametresiyle verilen değer gösterilmez; görünmeyen karakter ya da satır sonu içeren değer de gösterilmez. |
| Ekip ya da ortamlar görünmüyor | Sol menüde “Proje values.yaml” kaynağının durumu; `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps \| grep "values source"`. Okunamayan her dosya için namespace, dal ve neden yazar. Depo adı kalıbı (`{namespace}` / `{project}`), dal adları (`AZURE_VALUES_BRANCH`, `AZURE_VALUES_OTHER_BRANCHES`), `AZURE_VALUES_PATH` ve PAT’in o depoları okuma yetkisi. Başka bir ortamda dalı ya da dosyası olmayan proje “yok” görünür, hata sayılmaz; bu ortamın dalında hiçbir projede dosya bulunamazsa kaynak “degraded” olur (adres, dal ya da yetki yanlıştır). Nedenler: `not valid YAML`, `anchors and aliases ... are not read`, `is not a mapping`, `HTTP 401`. `read differently by the chart`, `batchDeploys` içinde tırnaksız yazılmış ve YAML’ın sayı ya da evet/hayır saydığı bir değer demektir: proje ekibi değeri tırnak içine alır. `cannot be shown as it is`, değerde görünmeyen ya da Latin olmayan bir karakter, baştaki/sondaki boşluk ya da satır sonu demektir. Ekip adı gösterilemiyorsa dosya okunur ama ekip boş kalır. |
| Pod `ImagePullBackOff` | `oc describe pod -n mlops-apps -l app.kubernetes.io/name=mlops-dashboard`: hangi container’ın imajı çekilemiyor. Uygulama imajı için registry adresi, digest ve pull secret (`oc secrets link mlops-dashboard <secret> --for=pull -n mlops-apps`); `oauth-proxy` için `OAUTH_PROXY_IMAGE`. |
| Route `503` veriyor ya da zaman aşımına uğruyor, pod `2/2` | NetworkPolicy router’ı içeri almıyor olabilir. Ayırmak için: `oc delete networkpolicy mlops-dashboard -n mlops-apps` ve yeniden deneyin (aynı `oc apply` geri getirir). Böyle düzeliyorsa ingress controller HostNetwork ile yayınlanıyordur (`oc get ingresscontroller default -n openshift-ingress-operator -o jsonpath='{.status.endpointPublishingStrategy.type}'`); NetworkPolicy’deki `namespaceSelector` etiketine `policy-group.network.openshift.io/host-network: ""` taşıyan ikinci bir `from` kaydı eklenir. Bu kayıt 8443 portunu host-network kaynaklarına da açar; o portta giriş isteyen proxy dinlediği için kabul edilebilir. NetworkPolicy’yi silinmiş bırakmayın. |
| Pod `1/2`, `oauth-proxy` yeniden başlıyor, log’unda `cookie_secret must be 16, 24, or 32 bytes` | `session_secret` 32 karakter değil: `openssl rand -hex 16` ile üretip yeniden uygulayın, sonra `oc rollout restart deployment/mlops-dashboard -n mlops-apps`. |
| Log’da `x509: certificate signed by unknown authority` (Azure, Nexus ya da LiteLLM) | Sunucu kurum içi bir sertifika otoritesi kullanıyor. Cluster’ın güvenilen CA paketi pod’a bağlanır (burada denenmedi): `oc create configmap mlops-dashboard-trusted-ca -n mlops-apps`, `oc label configmap mlops-dashboard-trusted-ca -n mlops-apps config.openshift.io/inject-trusted-cabundle=true`, `oc set volume deployment/mlops-dashboard -n mlops-apps -c dashboard --add --name=trusted-ca --type=configmap --configmap-name=mlops-dashboard-trusted-ca --mount-path=/etc/trusted-ca --read-only`, `oc set env deployment/mlops-dashboard -n mlops-apps -c dashboard SSL_CERT_FILE=/etc/trusted-ca/ca-bundle.crt`. Kurum CA’sı cluster’ın paketinde yoksa ConfigMap, CA dosyasından oluşturulur: `oc create configmap mlops-dashboard-trusted-ca -n mlops-apps --from-file=ca-bundle.crt=<kurum-ca.pem>`. TLS doğrulaması kapatılamaz. |
| “Ortak ekranlar” uyarısı | Ekran dosyası `AZURE_SCREENS_PATH` yolunda yok (`HTTP 404`) ya da geçersiz; uyarı nedeni yazar. Boş başlangıç dosyası: `{ "version": 1, "screens": [] }`. |
| Yönetici sayfasında yapılan düzenleme başkalarında görünmüyor | Taslak yalnız tarayıcıda durur: JSON’u “Dışa aktar” ile alınıp ekran dosyasına eklenmeli ve kayıtta `"replaces"` alanı bulunmalıdır. Aynı sayfanın yerini alan iki kayıt varsa ikincisi atlanır ve “Ortak ekranlar” uyarısında yazar. |
| Bir kaynak türü görünmüyor | CRD sürümü farklı olabilir: `oc api-resources \| grep -i -E "kserve\|argoproj\|keda"`, sonra ilgili `*_RESOURCE` parametresi. |

### Güncelleme Ve Kaldırma

`0.0.38` ve öncesinden geçerken: kullanıcıların o sürümde açtığı oturumlarda token yoktur; uygulama onlardan bir kez yeniden giriş ister.

```sh
# Yeni sürüm: params dosyasında IMAGE değiştirilir, aynı komut yeniden çalıştırılır
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -

# Kaldırma
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc delete -f -
oc delete -f deploy/access.prod.yaml
```

### Erişim Ve Yetki

- **Giriş.** Uygulama yalnızca pod içinde `127.0.0.1` üzerinde dinler; dışarıdan tek giriş oauth-proxy’dir. Kullanıcı OpenShift hesabıyla giriş yapar. Tek istisna, `SHARE_LINKS=on` iken geçerli bir [paylaşım bağlantısının](docs/paylasim.md#paylaşım-bağlantısı-ve-power-bi) adresleridir: girişsiz açılır ve yalnızca o sayfanın izleyici verisini verir.
- **Yetki.** Proxy, kullanıcının OpenShift oturum token’ını uygulamaya iletir; uygulama bu token ile OpenShift’e kullanıcının kim olduğunu sorar (`users/~`) ve yanıttaki grupları yetki dosyasındaki listelerle karşılaştırır. Token’ın, proxy’nin giriş yaptırdığı kullanıcıya ait olması gerekir; başkasının token’ı kabul edilmez. Token yalnızca bu soru için kullanılır; loglanmaz ve saklanmaz. Kapsamı `user:info` olduğundan kullanıcının kimliğini okumaktan başka bir işe yaramaz. Yanıt bir dakika saklanır. OpenShift’e ulaşılamazsa kullanıcı yalnızca `*` ile herkese verilmiş olanı alır ve arayüz yeniden dener; token’ın süresi dolmuşsa arayüz yeniden giriş ister.
- **Sunucunun viewer’a vermediği.** Yönetici (`managers`) her konuda viewer gibi işlem görür. Listelerin hiçbirinde olmayan kullanıcıya hiçbir veri ucu yanıt vermez (`403`). Viewer’a `/api/litellm` (anahtarlar, takımlar, kullanıcılar) ve `/api/history` (dakikalık replika geçmişi) kapalıdır; `/api/dashboard` yanıtından imajlar, storage adresleri, veritabanı sunucuları, işlerin deney kimliği ve satır sınırı, proje açıklamaları ve `values.yaml` kayıtları, node adları, cluster’ın ham hata metinleri, console bağlantıları ve registry adresleri çıkarılır; `/api/screens` yalnızca yöneticiler için hazırlanmış ve kullanıcının gruplarına açık ekranları, grup listesi olmadan verir; `/api/insight` özel metriklerden yalnızca o ekranlardakileri verir. Yani viewer, API’yi doğrudan çağırsa da Yönetici görünümünün gösterdiğinden fazlasını alamaz.
- **Viewer’ın gördüğü.** Model ve iş adları, namespace’leri, ekipleri, durumları, replika ve GPU sayıları, ölçek planı, kullanım ve erişilebilirlik rakamları, modellerin endpoint adresleri, işlerin tablo adları (sunucusuz) ya da tablolarının belirsiz olduğu, projelerin hangi ortamlarda kurulu olduğu, batch metrikleri, dönem raporunun toplamları (model ve model grubu başına satır, istek, token ve harcama): Yönetici görünümünün içeriği. `viewers` listesine `*` yazmak bu bilgiyi giriş yapabilen herkese açar.
- **Arayüz kuralı olan.** Kişisel ekranlar tarayıcıda durduğu için “ekranı yalnızca editör oluşturur” kuralı arayüz kuralıdır. Hangi yönetici sayfasının hangi rolün menüsünde görüneceği de bir düzen kuralıdır, veri sınırı değildir: sunucu `/api/pages` yanıtında sayfayı gizler, ama sayfanın kullandığı veri uçları yönetici ve viewer’a aynı veriyi verir. Sunucudaki yazma uçları (`/api/pages/<id>`, `/api/pages/screens/<id>`, `/api/pages/shares`) yalnızca editöre açıktır.
- **Oturum.** `SESSION_DURATION` kadar sürer (varsayılan 8 saat); süre dolunca açık sayfanın yenilenmesi gerekir. Gruptan çıkarılan kullanıcı yetkisini en geç bir dakikada kaybeder.
- **Ağ.** Route TLS (reencrypt) ve HSTS ile yayınlanır. NetworkPolicy pod’a yalnızca OpenShift router’dan ve yalnızca proxy portundan erişim verir. Çıkış trafiği kısıtlanmaz; isteniyorsa EgressFirewall ile API sunucusu, OAuth adresi, Azure DevOps, Nexus ve DNS’e izin verin.

### RBAC

ServiceAccount’a ClusterRole ile yalnızca `list` ve `watch` izni verilir:

- `argoproj.io`: `cronworkflows`, `workflows`
- core: `pods`, `namespaces`
- `serving.kserve.io`: `inferenceservices`, `servingruntimes`, `llminferenceservices`
- `keda.sh`: `scaledobjects`

Metrikler için ServiceAccount ayrıca OpenShift’in hazır `cluster-monitoring-view` ClusterRole’üne bağlanır (Thanos querier’dan yalnızca okuma). Yetki kontrolü için ServiceAccount’a ek izin verilmez ve Role/RoleBinding oluşturulmaz: kullanıcının grupları kullanıcının kendi token’ıyla okunur. Açılışta her API discovery ile kontrol edilir: cluster’da sunulmayan bir kaynak atlanır, loglanır ve kaynak durumunda gösterilir.

## Konfigürasyon

Ortama özgü bütün değerler `deploy/openshift.yaml` Template’inin parametreleridir; Template bunları `<APP_NAME>-config` ConfigMap’ine yazar. Kodda varsayılan değer yoktur; eksik veya hatalı anahtarlar açılışta tek bir hata mesajında listelenir ve servis başlamaz. 0.0.40’ta eklenen üç anahtar (`AZURE_VALUES_OTHER_BRANCHES`, `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES`) 0.0.41’de eklenen iki anahtar (`REPORT_TIMEZONE`, `REPORT_DATA_DIR`) 0.0.48’de eklenen iki anahtar (`SHARE_LINKS`, `EMBED_ALLOWED_ORIGINS`) 0.0.52’de eklenen e-posta anahtarları (`MAIL_ENABLED`, `SMTP_*`, `MAIL_ALLOWED_DOMAINS`) ve 0.0.53’te eklenen ortam anahtarları (`ENVIRONMENT_ID`, `ENVIRONMENT_NAME`, `ENVIRONMENTS_FILE`, `ENVIRONMENT_SECRETS_DIR`) isteğe bağlıdır: eski bir ConfigMap’te yoklarsa uygulama yine başlar.

| Anahtar | Açıklama |
|---|---|
| `HTTP_ADDR`, `WEB_DIR` | Dinlenen adres (`127.0.0.1:8080`; dışarıdan tek giriş oauth-proxy’dir) ve arayüz dosyalarının dizini. |
| `OPENSHIFT_CONSOLE_URL` | OpenShift console adresi; kaynak adlarının yanındaki ↗ linkleri burada açılır. |
| `UI_REFRESH_INTERVAL` | Arayüzün yenileme aralığı (ör. `30s`). |
| `UPSTREAM_TIMEOUT` | Azure, Nexus, LiteLLM ve yönetici metrikleri için HTTP zaman aşımı. Ölçek geçmişi sorguları kendi 30 saniyelik sınırını kullanır. |
| `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` | Proje JSON’unun Azure Repos konumu. |
| `ACCESS_FILE` | Yetki dosyasının yolu (Template, yetki ConfigMap’ini `/etc/mlops-monitor/access/access.yaml` olarak bağlar). Zorunludur; dosya yoksa ya da bozuksa uygulama başlamaz (yanlışlıkla herkese açık kalmasın diye). Dosya 30 saniyede bir yeniden okunur. |
| `AZURE_VALUES_REPO_URL_TEMPLATE`, `AZURE_VALUES_BRANCH`, `AZURE_VALUES_PATH` | Projelerin kendi depoları ve içlerindeki `values.yaml`: projenin ekibi, adı, açıklaması ve ortam başına `batchDeploys` kayıtları buradan okunur. `AZURE_VALUES_BRANCH` bu cluster’ın ortamının dalıdır (ör. `UAT`). Adres `AZURE_REPO_URL` ile aynı sunucuda olmalıdır (PAT yalnızca oraya gönderilir). `{namespace}` (projenin namespace’i) ya da `{project}` (proje listesindeki anahtar) yalnızca `/_git/` sonrasındaki depo adında kullanılır, ör. `https://dev.azure.com/ORG/PROJECT/_git/{namespace}`, `…/_git/app-{namespace}` ya da kurum içi Azure DevOps Server’da `https://git.example.com/DefaultCollection/PROJECT/_git/{namespace}`; yanında yalnızca harf, rakam, `.`, `_`, `-` bulunabilir. Anahtarı depo adı olamayacak bir proje (içinde `/`, boşluk vb.) için istek yapılmaz. Adres boşsa kapalıdır. Azure PAT’in bu depoları okuyabilmesi gerekir. |
| `AZURE_VALUES_OTHER_BRANCHES` | İsteğe bağlı. Diğer ortamların dalları, virgülle (ör. `PROD,PROD2`); her projede okunur. Dalı ya da dosyası olmayan proje o ortamda “yok” görünür, hata sayılmaz. Dal adlarında yalnızca harf, rakam ve `._-/` bulunabilir (en çok 100 karakter, en çok 10 dal). Boşsa yalnızca `AZURE_VALUES_BRANCH` okunur. |
| `AZURE_SCREENS_PATH` | Ortak ekran dosyasının aynı depodaki yolu. Boşsa ortak ekranlar kapalıdır; yönetici sayfalarının herkes için düzenlenebilmesi de bu dosyaya bağlıdır. |
| `MANAGER_SHOW_PROBLEMS` | İsteğe bağlı, `on` (varsayılan; yoksa ya da boşsa da) ya da `off`; başka değer açılış hatasıdır. `off` ise Yönetici görünümünde sorun listesi, sorun sayıları ve sorun rozeti gösterilmez; MLOps görünümü değişmez. Sunucu yalnızca ayarı bildirir (`managerProblems`), gizlemeyi arayüz yapar. |
| `SHARE_LINKS` | İsteğe bağlı, `on` (varsayılan; yoksa ya da boşsa da) ya da `off`; başka değer açılış hatasıdır. `on` ise editörler girişsiz açılan [paylaşım bağlantısı](docs/paylasim.md#paylaşım-bağlantısı-ve-power-bi) oluşturabilir. `off` iken bütün paylaşım adresleri `404` verir. |
| `EMBED_ALLOWED_ORIGINS` | İsteğe bağlı. Paylaşım sayfasını çerçevede (`<iframe>`) gösterebilecek siteler, tam origin olarak, virgülle (ör. `https://app.powerbi.com`): `https`, küçük harfli ASCII alan adı (uluslararası ad `xn--` biçiminde), port verilirse 1–65535, yol ve boşluk yok, en çok 10; alt alan adlarının hepsi için başa `*.` yazılabilir (ör. `https://*.powerbi.com`; ardından en az iki etiket gelmeli, `https://*.com` kabul edilmez, `*` başka yerde olamaz; `*.co.uk`, `*.com.tr`, `*.github.io` gibi ortak sonekler reddedilir, kural [Paylaşım Bağlantısı Ve Power BI](docs/paylasim.md#paylaşım-bağlantısı-ve-power-bi)’dadır; yalnızca şirketin denetlediği ya da güvendiği alan adları yazılır); uymayan değer açılış hatasıdır. Boşsa paylaşım sayfası da çerçevelenemez. Uygulamanın diğer sayfalarını etkilemez. |
| `MAIL_ENABLED`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, `SMTP_ALLOW_PLAIN`, `SMTP_FROM`, `MAIL_ALLOWED_DOMAINS` | İsteğe bağlı; `MAIL_ENABLED` yoksa ya da `off` ise diğerleri okunmaz. Açıkken `SMTP_HOST`, `SMTP_FROM`, `MAIL_ALLOWED_DOMAINS` zorunludur; `SMTP_TLS=none` yalnız `SMTP_ALLOW_PLAIN=on` ile kabul edilir; uymayan değer açılış hatasıdır. Her birinin ne işe yaradığı [E-Posta Raporları](docs/eposta.md#e-posta-raporları)’ndadır. `SMTP_USERNAME`, `SMTP_PASSWORD` Secret’tan gelir. |
| `CUSTOM_METRICS` | `on` ise ekran dosyasındaki özel metrikler (PromQL) çalıştırılır; varsayılan kapalıdır. Açmadan önce bkz. [docs/ekranlar.md](docs/ekranlar.md#özel-metrikler). |
| `PROJECT_REFRESH_INTERVAL` | Proje JSON’unun ve ekran dosyasının yenilenme aralığı. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | `{namespace}` ve `{imageId}` içeren manifest URL şablonu. |
| `IMAGE_CACHE_TTL`, `REGISTRY_CHECK_CONCURRENCY` | Nexus sonuç cache süresi ve eşzamanlı kontrol sayısı. |
| `REGISTRY_CHECK_METHOD` | `HEAD` (varsayılan) ya da `GET`: Nexus’a imajın nasıl sorulduğu. `HEAD` manifesti aktarmaz, `GET` aktarır. Nexus’un bir `HEAD` isteğini “son indirilme” sayıp saymadığı Nexus’a bağlıdır ve orada denenmelidir ([Nexus Image Kontrolü](#nexus-image-kontrolü)). `GET` yalnızca Nexus `HEAD` isteğine yanıt vermiyorsa kullanılır. |
| `THANOS_URL` | Ölçek geçmişi ve yönetici metrikleri için Thanos querier adresi. `https://` ile başlamalıdır (ServiceAccount token’ı gönderilir). Boşsa bu bölümler kapalıdır. |
| `LITELLM_URL`, `LITELLM_MASTER_KEY` | LiteLLM adresi (ConfigMap) ve anahtarı (Secret). İkisi birlikte verilir; ikisi de boşsa LiteLLM sayfaları kapalıdır. `http://` adres açılışta uyarı loglar. |
| `LLM_RUNTIME_IMAGE_KEYWORDS`, `ML_RUNTIME_IMAGE_KEYWORDS` | Virgülle ayrılmış image anahtar kelimeleri. |
| `GPU_RESOURCE_NAME`, `MIG_RESOURCE_PREFIX` | GPU kaynak adı (`nvidia.com/gpu`) ve MIG dilimi öneki (`nvidia.com/mig-`). |
| `GPU_FULL_NAME` | İsteğe bağlı. Tam GPU’nun ekrandaki adı (ör. `GH200`); yoksa `GPU`. Harf, rakam, boşluk, `.`, `_`, `-`; en çok 40 karakter. |
| `GPU_SHOWN_PROFILES` | İsteğe bağlı. Gösterilen MIG profilleri, virgülle (ör. `1g.20gb,2g.20gb,4g.40gb`); boşsa hepsi (Thanos’tan gelen ve profil adı biçiminde olmayan ad gösterilmez). Kapasite sayfasındaki profil listesini ve MIG tablosunu sınırlar. |
| `BATCH_METRICS_NAMESPACE` | İsteğe bağlı. Batch metriklerini (`mlops_batch_*`) yayımlayan exporter’ın namespace’i; verilirse yalnızca orada toplanan seriler okunur. Boşsa her namespace’ten okunur. Namespace adı kuralına uymalıdır. |
| `REPORT_TIMEZONE` | İsteğe bağlı. [Dönem raporunun](docs/donem-raporu.md#dönem-raporu) günlerini sayan IANA saat dilimi (Template’te `Europe/Istanbul`); yoksa ya da boşsa UTC. Gerekli, çünkü “bugün”, “bu hafta” ve “bu ay” yöneticinin takvimine göre kesilmelidir; UTC’de gün Türkiye saatiyle 03:00’te başlardı. Geçersiz ad açılış hatasıdır. LiteLLM harcama günleri her durumda UTC günüdür. |
| `REPORT_DATA_DIR` | İsteğe bağlı. Dönem raporunun `report.json`, düzenlenen yönetici sayfalarının `pages.json` ve e-posta şablonlarıyla gönderimlerinin `mail.json` dosyasını yazdığı dizin; Template bunu uygulamanın kendi diskine (`/var/lib/mlops-monitor/report`) ayarlar. Gerekli, çünkü Thanos genellikle yalnızca birkaç hafta saklar: aylık ve yıllık rakamlar ancak uygulama ayları kendisi tutarsa mümkündür. Temiz, mutlak bir yol olmalıdır. Boşsa hiçbir şey yazılmaz, rapor yalnızca kaynakların o an tuttuğu günleri kapsar ve yönetici sayfaları düzenlenemez. Uygulamanın yazdığı tek yer burasıdır. |
| `CRONWORKFLOW_RESOURCE`, `WORKFLOW_RESOURCE`, `INFERENCE_SERVICE_RESOURCE`, `SERVING_RUNTIME_RESOURCE`, `LLM_INFERENCE_SERVICE_RESOURCE`, `SCALED_OBJECT_RESOURCE` | İzlenen API’ler, `group/version/resource` biçiminde. |
| `ENVIRONMENT_ID`, `ENVIRONMENT_NAME` | İsteğe bağlı. Bu kümenin, yani yerel ve varsayılan [ortamın](docs/ortamlar.md#ortamlar) kimliği (`a-z`, `0-9`, `-`, en çok 20; yoksa `local`) ve ekrandaki adı (1–40 karakter; yoksa “Bu küme”). Kural dışı değer açılış hatasıdır. |
| `ENVIRONMENTS_FILE`, `ENVIRONMENT_SECRETS_DIR` | İsteğe bağlı. Diğer ortamların listesi (`environments.yaml`) ve token’larının dizini; Template bunları isteğe bağlı ConfigMap ve Secret bağlamalarına ayarlar. Dosya ya da yol yoksa yalnız bu küme okunur. Temiz, mutlak yol olmalıdır. Ayrıntı: [Ortamlar](docs/ortamlar.md#ortamlar). |

Azure PAT ve LiteLLM anahtarı Secret’tan okunur ve loglanmaz. Template bu Secret’ları oluşturmaz, adına ve anahtarına göre başvurur ([kurulum, 2. adım](#2-secret)). LiteLLM için master key yerine yalnızca okuma yetkili bir anahtar (`proxy_admin_viewer` rolü) ve `https` adres önerilir.

### Proje JSON’u

```json
{
  "PAYMENTS_API": { "Serving": ["BATCH"] },
  "METIN_ANALIZ": { "Serving": ["BATCH"] }
}
```

Yalnızca proje key’leri kullanılır: key küçük harfe çevrilir ve `_` karakterleri `-` olur; sonuç namespace adıdır (`PAYMENTS_API` → `payments-api`). Geçerli bir namespace adı vermeyen key (boşluk, `/`, `.` içeren) atlanır ve proje listesi kaynağının durumunda sayılır. Azure geçici olarak erişilemezse son başarılı liste kullanılır ve kaynak “Sorunlu” görünür.

### Nexus Image Kontrolü

CronWorkflow spec’indeki her `image:` alanı okunur. Adında CronWorkflow’un namespace’i geçen image ve, proje `values.yaml`’ı okunuyorsa, bu cluster’ın ortamındaki `batchDeploys[].imageId` değerleri kontrol edilir; image ID son `:` sonrasıdır (digest için `@` sonrası) ve yalnızca geçerli bir etiket ya da `sha256:` digest’i ise URL’ye konur. HTTP 200 `Mevcut`, 404 `Bulunamadı`, diğer durumlar `Hata` olarak gösterilir. Yönlendirme (`3xx`) izlenmez ve `Hata` sayılır: giriş sayfasına yönlendiren ve o sayfası `200` dönen bir Nexus her imajı “Mevcut” gösterirdi.

İstek `HEAD` ile yapılır (`REGISTRY_CHECK_METHOD`): manifest aktarılmaz. Nexus’un bir `HEAD` isteğini imajın “Last downloaded” (son indirilme) zamanına yazıp yazmadığı ise Nexus’un sürümüne ve ayarına bağlıdır; burada doğrulanmadı. Temizlik kuralları bu zamana göre çalışıyorsa kurulumdan önce denenmelidir:

1. Nexus arayüzünde bilinen bir imajın manifest asset’ini açın ve “Last downloaded” değerini not edin.
2. Aynı manifesti `HEAD` ile isteyin: `curl -sI -H 'Accept: application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' https://nexus.example.com/repository/docker-internal/v2/mlops/app-ornek-skor/manifests/v1`
3. Asset’i yeniden açın ve değeri karşılaştırın. Değiştiyse kontrol, temizlik kurallarının gözünde imajı “kullanılıyor” gösterir; kuralı buna göre düzenleyin ya da `IMAGE_CACHE_TTL` ile kontrol sıklığını düşürün.

`NEXUS_MANIFEST_URL_TEMPLATE` hosted bir depoyu göstermelidir. Proxy ya da group depoda bir `HEAD` isteği, Nexus’un manifesti upstream’den çekmesine yol açabilir.
