/** The invented seeds of the demo data: models, batch jobs, teams and empty projects. */
import type { Model, Project } from '../types.ts'

export type ModelSeed = [namespace: string, name: string, runtime: string, format: string, gpu: number, replicas: [number, number], state?: Model['state'], reason?: string, message?: string]

/** Models running on MIG slices instead of full GPUs (per replica). */
export const MIG_BY_MODEL: Record<string, Record<string, number>> = {
  'phi-3-mini-dev': { '4g.40gb': 1 },
  'bge-m3-embedding': { '2g.20gb': 1 },
  'fraud-xgboost': { '1g.20gb': 1 },
  'ocr-detector': { '1g.20gb': 1 },
  'ocr-recognizer': { '1g.20gb': 2 },
  'wav2vec2-tr': { '2g.20gb': 1 },
}

/** Invented teams per namespace (project.team of the values.yaml); a namespace missing here has none. */
export const TEAMS: Record<string, string> = {
  'chatbot-asistan': 'Dil Teknolojileri', 'belge-ozet': 'Dil Teknolojileri', 'metin-analiz': 'Dil Teknolojileri', 'ses-tanima': 'Dil Teknolojileri',
  'rag-platform': 'Platform', 'ml-sandbox': 'Platform', 'ocr-servis': 'Platform',
  'fraud-detection': 'Risk', 'kredi-skor': 'Risk', 'dolandiricilik-kural': 'Risk',
  'churn-tahmin': 'Müşteri', 'musteri-segment': 'Müşteri', 'kampanya-oneri': 'Müşteri',
  'fiyat-optimizasyon': 'Analitik', 'adres-eslestirme': 'Analitik', 'yeni-skor-model': 'Analitik', 'eski-rapor': 'Analitik',
}

export const LLM_IMAGE = 'quay.io/modh/vllm:rhoai-2.19-cuda'
export const TRITON_IMAGE = 'nvcr.io/nvidia/tritonserver:24.08-py3'

export const LLM_SEEDS: ModelSeed[] = [
  ['chatbot-asistan', 'llama-3-1-8b-chat', 'vllm-runtime', 'vLLM', 1, [1, 3]],
  ['chatbot-asistan', 'qwen2-5-14b-instruct', 'vllm-runtime', 'vLLM', 2, [1, 2]],
  ['belge-ozet', 'mistral-7b-ozet', 'vllm-runtime', 'vLLM', 1, [1, 2]],
  ['belge-ozet', 'granite-3-1-8b-ozet', 'vllm-runtime', 'vLLM', 1, [1, 1], 'NotReady', 'RevisionFailed', 'Container kserve-container: CUDA out of memory (OOMKilled)'],
  ['rag-platform', 'llama-3-1-70b-instruct', 'vllm-multinode', 'vLLM', 4, [1, 1]],
  ['rag-platform', 'bge-m3-embedding', 'vllm-runtime', 'vLLM', 1, [1, 4]],
  ['metin-analiz', 'metin-duzeltme-llm', 'vllm-runtime', 'vLLM', 1, [0, 2]],
  ['ml-sandbox', 'llm-smoke-test', 'vllm-runtime', 'vLLM', 1, [1, 1], 'Unknown'],
  ['ml-sandbox', 'phi-3-mini-dev', 'vllm-runtime', 'vLLM', 1, [1, 1]],
  ['ses-tanima', 'whisper-large-v3', 'vllm-runtime', 'vLLM', 1, [1, 2]],
]

export const LLMISVC_SEEDS: ModelSeed[] = [
  ['rag-platform', 'granite-rag-llmd', 'LLMInferenceService', 'granite-3.1-8b-instruct', 1, [2, 2]],
  ['chatbot-asistan', 'llama-guard-3', 'LLMInferenceService', 'llama-guard-3-8b', 1, [1, 1], 'NotReady', 'MinimumReplicasUnavailable', 'Deployment does not have minimum availability: 0/1 pods ready'],
]

export const ML_SEEDS: ModelSeed[] = [
  ['fraud-detection', 'fraud-xgboost', 'triton-runtime', 'onnx', 0, [2, 6]],
  ['fraud-detection', 'fraud-graph-gnn', 'triton-runtime', 'pytorch', 1, [1, 2]],
  ['kredi-skor', 'kredi-skor-lgbm', 'triton-runtime', 'onnx', 0, [2, 4]],
  ['kredi-skor', 'limit-onerici', 'triton-runtime', 'onnx', 0, [1, 2], 'NotReady', 'ModelLoadFailed', 'failed to load model limit-onerici: version 3 not found in model repository'],
  ['churn-tahmin', 'churn-catboost', 'triton-runtime', 'onnx', 0, [1, 3]],
  ['musteri-segment', 'segment-kmeans', 'triton-runtime', 'python', 0, [1, 1]],
  ['ocr-servis', 'ocr-detector', 'triton-runtime', 'tensorrt', 1, [1, 3]],
  ['ocr-servis', 'ocr-recognizer', 'triton-runtime', 'tensorrt', 1, [1, 3]],
  ['metin-analiz', 'metin-siniflandirici', 'triton-runtime', 'onnx', 0, [1, 2]],
  ['fiyat-optimizasyon', 'fiyat-elastikiyet', 'triton-runtime', 'python', 0, [1, 2]],
  ['ses-tanima', 'wav2vec2-tr', 'triton-runtime', 'pytorch', 1, [1, 2]],
  ['ml-sandbox', 'triton-ensemble-dev', 'triton-runtime', 'ensemble', 0, [1, 1], 'Unknown'],
  ['musteri-segment', 'oneri-motoru', 'triton-runtime', 'tensorflow', 0, [1, 2]],
  ['churn-tahmin', 'churn-explainer', 'triton-runtime', 'python', 0, [1, 1], 'NotReady', 'RevisionMissing', 'Revision "churn-explainer-predictor-00004" failed with message: ImagePullBackOff'],
]

export const BATCH_SEEDS: [namespace: string, name: string, schedule: string][] = [
  ['metin-analiz', 'gunluk-skorlama', '0 2 * * *'],
  ['metin-analiz', 'model-yeniden-egitim', '0 4 * * 1'],
  ['kredi-skor', 'kredi-skor-batch', '30 1 * * *'],
  ['kredi-skor', 'erken-uyari-raporu', '0 */6 * * *'],
  ['fraud-detection', 'fraud-gece-tarama', '15 0 * * *'],
  ['fraud-detection', 'feature-guncelleme', '*/30 * * * *'],
  ['churn-tahmin', 'churn-haftalik', '0 5 * * 1'],
  ['churn-tahmin', 'churn-gunluk-skor', '0 3 * * *'],
  ['musteri-segment', 'segment-yenileme', '0 6 * * *'],
  ['musteri-segment', 'oneri-precompute', '0 */4 * * *'],
  ['fiyat-optimizasyon', 'fiyat-hesaplama', '0 7 * * *'],
  ['fiyat-optimizasyon', 'rakip-fiyat-cekme', '0 */2 * * *'],
  ['belge-ozet', 'toplu-ozetleme', '0 22 * * *'],
  ['ocr-servis', 'arsiv-ocr', '0 23 * * 0-4'],
  ['rag-platform', 'vektor-indeksleme', '0 1 * * *'],
  ['rag-platform', 'dokuman-senkron', '*/15 * * * *'],
  ['ses-tanima', 'cagri-transkript', '0 */3 * * *'],
  ['ml-sandbox', 'drift-izleme', '0 8 * * *'],
  ['ml-sandbox', 'veri-kalite-kontrol', '0 9 * * 1-5'],
  ['chatbot-asistan', 'konusma-analizi', '30 23 * * *'],
]

export const CUSTOM_SEEDS: ModelSeed[] = [
  ['kampanya-oneri', 'kampanya-skor-api', 'custom-fastapi-runtime', 'sklearn', 0, [2, 4]],
  ['kampanya-oneri', 'segment-api', 'custom-fastapi-runtime', 'sklearn', 0, [1, 2], 'NotReady', 'MinimumReplicasUnavailable', 'Deployment does not have minimum availability'],
  ['adres-eslestirme', 'adres-normalize', 'custom-torchserve', 'pytorch', 1, [1, 2]],
  ['dolandiricilik-kural', 'kural-motoru', 'custom-java-runtime', 'pmml', 0, [2, 2]],
]

/** Projects not represented by any resource above: one without a namespace, one empty. */
export const EMPTY_PROJECTS: Project[] = [
  { key: 'ESKI_KAMPANYA', namespace: 'eski-kampanya', namespaceExists: false, cronWorkflows: 0, inferenceServices: 0, pods: 0 },
  { key: 'YENI_SKOR_MODEL', namespace: 'yeni-skor-model', namespaceExists: true, cronWorkflows: 0, inferenceServices: 0, pods: 0 },
  { key: 'BELGE_SINIFLANDIRMA', namespace: 'belge-siniflandirma', namespaceExists: true, cronWorkflows: 0, inferenceServices: 0, pods: 0 },
  // values.yaml switches its only job off: nothing is expected to run
  { key: 'ESKI_RAPOR', namespace: 'eski-rapor', namespaceExists: true, cronWorkflows: 0, inferenceServices: 0, pods: 0 },
]
