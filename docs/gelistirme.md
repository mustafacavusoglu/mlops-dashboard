# Geliştirme

Go 1.26 ve Node.js 22 gerekir.

```sh
# Arayüzü dummy verilerle çalıştırma (backend gerekmez)
cd web && npm ci && npm run dev              # http://localhost:5173
DEMO_THANOS=off npm run dev                  # Thanos kapalıyken görünüm
DEMO_SCREENS=off npm run dev                 # ortak ekran dosyası yokken görünüm
DEMO_ROLE=viewer npm run dev                 # viewer rolünün gördüğü (DEMO_ROLE=none: yetkisiz kullanıcı)
DEMO_ROLE=viewer DEMO_GROUPS=mlops npm run dev  # mlops grubundaki viewer: gruba yayınlanmış ekranı da görür

# Testler ve build
go vet ./... && go test -race -count=1 ./...
npm test --prefix web
npm run build --prefix web
docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/monitor:<sürüm> --push .
```

`npm run dev`, Vite dev sunucusunda `/api/*` isteklerini `web/src/mock/` içindeki dummy veriyle yanıtlar. Bu dosyalar yalnızca dev sunucusunda yüklenir, production bundle’a girmez.

| Paket | Görev |
|---|---|
| `cmd/dashboard` | Kaynakları başlatır, `/api` yollarını bağlar; `probe` alt komutu container probe’udur. |
| `internal/config` | Ortam değişkenlerini okur ve doğrular. |
| `internal/cluster` | Informer watcher’ı; cache’e yalnızca okunan alanları alır. |
| `internal/access` | Yetki dosyasını okur, kullanıcının OpenShift gruplarını kullanıcının token’ıyla öğrenir ve rolünü belirler: `GET /api/me`, tüm API’nin ve editöre özel uçların koruması. |
| `internal/azure` | Azure Repos’tan tek dosya okur (proje listesi, ekran dosyası, projelerin `values.yaml`’ı). |
| `internal/projects` | Proje JSON’unu namespace listesine çevirir. |
| `internal/values` | Her projenin `values.yaml` dosyasını her ortamın dalında okur: ekip, ad, açıklama ve `batchDeploys` kayıtları. |
| `internal/display` | Başkasının yazdığı bir adın gösterilebilir olup olmadığı kuralı (`values.yaml`, CronWorkflow ortam değişkenleri). |
| `internal/yamlsafe` | Başkasının yazdığı küçük YAML dosyalarını (yetki dosyası, `values.yaml`) açmadan okur: alias yok, tek belge, sınırlı boyut, anahtarlar harfi harfine. |
| `internal/screens` | Ortak ekran dosyasını doğrular: `GET /api/screens`. |
| `internal/pages` | Editörlerin düzenlediği yönetici sayfaları ve kimin göreceği (`pages.json`): `GET /api/pages`, `PUT`/`DELETE /api/pages/<id>`; e-posta şablonları, gönderimleri ve zamanlayıcı (`mail.json`, `/api/mail`). |
| `internal/datafile` | Uygulamanın dosya yazan tek yeri: `REPORT_DATA_DIR` içinde tüm dosyayı geçici dosya ve yeniden adlandırmayla yazar, bozuk dosyayı kenara alır. |
| `internal/batch` | CronWorkflow satırları, işlerin tabloları (ortam değişkenlerinden), çalışma geçmişi ve image kontrolleri. |
| `internal/serving` | Modelleri sınıflandırır, runtime’ı çözer, KEDA planını hesaplar. |
| `internal/schedule` | Cron ifadelerini hata vermeden ayrıştırır. |
| `internal/registry` | Nexus manifest kontrolü ve TTL cache. |
| `internal/thanos` | Thanos için salt okunur istemci. |
| `internal/history` | Ölçek geçmişi (plan ve gerçek replika): `GET /api/history`. |
| `internal/insight` | Yönetici metrikleri ve özel metrikler: `GET /api/insight`. |
| `internal/dashboard` | Küme anlık görüntüsü: `GET /api/dashboard` (viewer’a yalnızca Yönetici görünümünün kullandığı kısım). |
| `internal/litellm` | LiteLLM listeleri, izinli alanlarla: `GET /api/litellm`. |
| `internal/webui` | Arayüz dosyaları, güvenlik başlıkları, ortak JSON yanıtı. |
| `internal/readonly` | Bütün istemcilerin üzerine kurulduğu taşıyıcı: `GET` ve `HEAD` dışındaki istekleri göndermeden reddeder. |
| `web/src` | React arayüzü: `pages/` (MLOps), `exec/` (yönetici görünümü, kart kataloğu, ekran düzenleyici), `litellm/`, `components/`, `lib/`. |
