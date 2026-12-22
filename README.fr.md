<div align="center">
  <img src="docs/logo.png" alt="Logo d’A1O Platform" width="120" />

  # A1O Platform

  **Une passerelle IA compatible avec les API OpenAI, Anthropic et Gemini.**

  [![CI](https://github.com/InfinRatio/a1o-platform/actions/workflows/ci.yml/badge.svg)](https://github.com/InfinRatio/a1o-platform/actions/workflows/ci.yml)
  [![Release](https://img.shields.io/github/v/release/InfinRatio/a1o-platform?include_prereleases)](https://github.com/InfinRatio/a1o-platform/releases)
  [![License](https://img.shields.io/badge/License-AGPL_v3.0-blue.svg)](LICENSE)
  ![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
  ![Node.js](https://img.shields.io/badge/Node.js-24-339933?logo=nodedotjs&logoColor=white)

  [English](README.md) · [简体中文](README.zh-CN.md) · [日本語](README.ja.md) · Français · [Русский](README.ru.md) · [Español](README.es.md)
</div>

---

A1O Platform est une passerelle IA maintenue de manière indépendante, issue de [One API](https://github.com/songquanpeng/one-api). Une seule instance donne accès à plusieurs fournisseurs de modèles et prend en charge les formats natifs OpenAI Chat Completions, OpenAI Responses, Anthropic Messages et Gemini generateContent. Studio est destiné aux utilisateurs. La console d’administration gère les canaux, les utilisateurs, les jetons, les quotas et les journaux d’utilisation. One API a été créé par JustSong et ses contributeurs.

> [!NOTE]
> A1O Platform dispose de ses propres versions et canaux d’assistance. Les versions, images Docker, sites de démonstration et canaux d’assistance de One API relèvent du projet d’origine.

## Fonctionnalités principales

- 🔌 **Quatre formats d’API natifs** — OpenAI Chat Completions, OpenAI Responses (avec exécutions en arrière-plan consultables et annulables), Anthropic Messages et Gemini `generateContent`. Le même jeton donne accès aux API d’embeddings, d’images, d’audio et de modération.
- 🌉 **Conversion entre protocoles** — la passerelle convertit les requêtes et les réponses, y compris en streaming. Les clients OpenAI accèdent aux canaux Anthropic, Gemini ou Responses. Les clients Anthropic accèdent aux canaux OpenAI Chat ou Gemini.
- 🔀 **Routage des requêtes** — répartition de la charge, correspondances entre noms de modèles, coefficients par groupe, comptes par abonnement connectés via OAuth (ChatGPT, Claude Code, Gemini CLI), priorité configurable aux abonnements et nouvelles tentatives avant le premier octet envoyé au client.
- 🤖 **Moteur conversationnel intégré** — Chat et Work partagent la boucle d’outils de [Norma v0.10.0](https://github.com/InfinRatio/norma-e/releases/tag/v0.10.0), avec sessions persistantes, exécution de code Python et Node en environnement isolé (rlimits et isolation réseau) et serveurs d’outils MCP (Model Context Protocol).
- 🧮 **Quotas et facturation** — quotas par jeton, journaux d’utilisation, codes de recharge, recharges en ligne et calcul du coût de chaque requête selon les tarifs configurés.
- 🖥️ **Interfaces Web** — Studio, à l’adresse `/`, propose Chat et son Playground multiprotocole, les tâches Work, un catalogue d’agents, des bibliothèques de documents privées et des outils d’image, de vidéo et d’audio. La console `/admin/` gère les canaux, les comptes fournisseurs, les utilisateurs, les journaux et les paramètres.
- 💾 **Stockage flexible** — PostgreSQL par défaut sous Docker Compose, avec prise en charge de SQLite et MySQL et Redis pour le cache et la synchronisation. Déploiement multinœud possible avec un nœud principal et des nœuds secondaires.
- 🛠️ **Technologies** — serveur Go et interfaces TypeScript avec Vite. Chaque compilation des interfaces commence par une vérification des types.

Les modèles et fonctionnalités disponibles dépendent du type de canal. Vérifiez sa configuration et testez le modèle avant la mise en production.

## Utiliser Studio

Dans la console d’administration, configurez un canal et activez les modèles pour votre groupe. Connectez-vous à Studio et sélectionnez un modèle. Le Playground et les outils multimédias utilisent votre session Studio. Les appels aux modèles sont déduits du quota du compte.

| Écran | Utilisation |
| --- | --- |
| **Chat → Playground** | Envoyez des requêtes natives OpenAI Chat Completions, OpenAI Responses, Anthropic Messages ou Gemini. Consultez le JSON brut ou les événements du flux, comparez deux modèles avec la même requête et copiez un exemple cURL. |
| **Espace de travail → Bibliothèques de connaissances** | Importez des fichiers privés TXT, Markdown, CSV, TSV, PDF, DOCX, XLSX, PPTX, JPEG, PNG, GIF ou WebP. Chat recherche le texte extrait et ouvre les passages cités. Par défaut, les limites sont de 16 Mio par fichier et de 256 Mio pour 64 fichiers au maximum par bibliothèque. Un administrateur peut modifier les limites de taille. Voir le [guide des bibliothèques](docs/knowledge-libraries.md). |
| **Génération d’images → Image / Vidéo** | Générez des images avec les modèles compatibles, dont Seedream sur Volcengine Ark et Gemini. Prévisualisez ou téléchargez les originaux et joignez-les à Chat ou Work. Seedream et les modèles d’image Gemini compatibles acceptent des références PNG, JPEG et WebP. Seedance sur Ark génère des vidéos de 5 à 8 s en 720p à partir de texte, avec une première image facultative. Gemini `gemini-omni-1.2-flash` génère des vidéos de 3 à 8 s en 360p à partir de texte. MiniMax H3 génère des vidéos de 4 à 15 s en 768P ou 2K à partir de texte, avec une première image facultative. |
| **Audio** | Synthétisez la parole et transcrivez des enregistrements importés avec Google Gemini, Alibaba DashScope, Volcengine Doubao, MiniMax ou ElevenLabs. Un modèle Gemini compatible permet aussi de traduire un enregistrement importé vers l’anglais. Écoutez ou téléchargez l’audio et exportez les transcriptions. |
| **Compte → Recharge** | Utilisez un code ou achetez un forfait de quota à l’unité via Stripe Checkout, Airwallex, EPay V1/V2, NOWPayments ou GMPay Edge, selon les moyens activés sur le site. |

L’exploitant définit les tarifs Ark avec `ARK_MEDIA_PRICES`, les tarifs MiniMax H3 par résolution avec `MINIMAX_VIDEO_PRICES` et les prix des forfaits avec `PAYMENT_PACKAGES`. Stripe, Airwallex, NOWPayments et GMPay utilisent des cents de dollar. EPay utilise un prix distinct en fens de yuan. Activez les devises et réseaux NOWPayments avec `NOWPAYMENTS_PAY_CURRENCIES` et configurez les modes de réception GMPay dans GMPay Edge. Le [guide des médias et des paiements](docs/media-and-payments.md) décrit la configuration et les tests.

Studio propose dix langues d’interface dans son en-tête, avec écriture de droite à gauche pour l’arabe et le persan. La console d’administration dispose de son propre choix entre le chinois et l’anglais.

Une instance unique peut utiliser SQLite sans Redis ni base vectorielle. Conservez la base de données et le volume de données lors d’une sauvegarde ou d’une migration. Les pièces jointes des conversations et les images et vidéos générées sont enregistrées sur disque.

Après connexion, le catalogue présente les modèles actifs et permet de les filtrer par groupe, catégorie et nom.

## Démarrage rapide avec Docker

Les commandes par défaut compilent l’application à partir des sources. Pour utiliser une image précompilée sous Linux amd64, consultez les [instructions GHCR](docs/database-deployment.md#deploy-a-prebuilt-image-from-ghcr).

Pour une nouvelle installation, exécutez les commandes suivantes avec Docker Compose et OpenSSL.

```sh
git clone https://github.com/InfinRatio/a1o-platform.git
cd a1o-platform
umask 077
cp .env.example .env
printf 'POSTGRES_PASSWORD=%s\nSESSION_SECRET=%s\n' "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" >> .env
docker compose up -d
```

Pour l’assistant web, entrez le `SETUP_CODE` configuré ou affiché au démarrage (`docker compose logs a1o-platform`). L’exécution de code nécessite Linux et Bubblewrap. Voir le [guide de déploiement](docs/release.md).

Au premier démarrage, ouvrez <http://localhost:3000/admin/setup> pour créer le compte root. Pour une installation sans intervention, fournissez `INITIAL_ROOT_PASSWORD` au conteneur avant son premier démarrage. Une fois l’initialisation terminée, ouvrez Studio à l’adresse <http://localhost:3000/> ou la console à l’adresse <http://localhost:3000/admin/>. Conservez le volume de données lors du remplacement du conteneur. Pour un déploiement public, configurez HTTPS et un `SESSION_SECRET` persistant.

Le déploiement Compose par défaut lance PostgreSQL et stocke ses données dans `./data/postgres`. Pour SQLite ou une base PostgreSQL ou MySQL existante, lancez `docker compose -f docker-compose.external.yml up -d` et définissez `SQL_DSN` pour les bases externes. Redis est facultatif.

Pour mettre à jour une ancienne installation avec MySQL intégré, conservez le répertoire du projet et les identifiants, puis lancez `docker compose -f docker-compose.mysql.yml up -d`. Sauvegardez, transférez et vérifiez les données avant de changer de base. Consultez le [guide de déploiement des bases](docs/database-deployment.md) pour la procédure et le retour arrière.

## Compiler depuis les sources

Utilisez Node.js 24, Go 1.27.1 et un compilateur C pour le pilote SQLite avec CGO. Exécutez les commandes depuis la racine du dépôt.

```sh
npm ci --legacy-peer-deps --prefix web/studio
npm run build --prefix web/studio
npm ci --legacy-peer-deps --prefix web/admin
npm run build --prefix web/admin
go build -o a1o-platform .
./a1o-platform --port 3000
```

Vite écrit les applications dans `web/build/studio` et `web/build/admin`. Le binaire Go intègre les deux. Norma pilote les modèles et la boucle d’outils de Chat et Work. A1O fournit les outils autorisés et assure le routage, la facturation, la persistance et la planification.

## Configurer et utiliser la passerelle

Définissez les variables d’environnement avant de démarrer le serveur.

| Variable | Rôle |
| --- | --- |
| `PORT` | Port HTTP, `3000` par défaut. |
| `SQL_DSN` | DSN MySQL ou URL `postgres://`. SQLite est utilisé si la variable est absente. |
| `SQLITE_PATH` | Chemin du fichier de base SQLite. |
| `SESSION_SECRET` | Secret stable des sessions, notamment pour les redémarrages et les répliques. |
| `REDIS_CONN_STRING` | URL de connexion Redis pour le cache. |
| `SYNC_FREQUENCY` | Intervalle de synchronisation du cache, en secondes. |
| `NODE_TYPE` | `master` ou `slave` pour un déploiement multinœud. |
| `FRONTEND_BASE_URL` | URL de redirection facultative de l’interface pour un nœud secondaire. |

Avec plusieurs instances, reliez tous les nœuds à la même base MySQL ou PostgreSQL, partagez le même `SESSION_SECRET` et configurez le rôle de chaque nœud ainsi que la synchronisation du cache. Pour les paramètres pris en charge, consultez le paquet [`common/config`](common/config).

Après connexion, ajoutez une clé de fournisseur dans **Canaux**, puis créez un jeton dans **Studio → Compte → Clés API**. Le même jeton authentifie les clients sur tous les points d’accès ci-dessous.

| Format du client | Point d’accès |
| --- | --- |
| OpenAI Chat Completions | `POST /v1/chat/completions` |
| OpenAI Responses | `POST /v1/responses` (arrière-plan : `GET /v1/responses/{id}`, `POST /v1/responses/{id}/cancel`) |
| Anthropic Messages | `POST /v1/messages` |
| Gemini | `POST /v1beta/models/{model}:generateContent` ou `:streamGenerateContent` (également sous `/v1`) |
| OpenAI Embeddings | `POST /v1/embeddings` |
| Images, audio et modération OpenAI | `POST /v1/images/generations`, `/v1/audio/speech`, `/v1/audio/transcriptions`, `/v1/audio/translations`, `/v1/moderations` |
| Évaluation SystemOne | `POST /v1/systemone` |

La conversion permet à un client Anthropic d’utiliser un canal OpenAI Chat ou Gemini. Les requêtes OpenAI Chat peuvent aussi passer par des comptes ChatGPT par abonnement via le format Responses.

Configurez `http://localhost:3000/v1` comme URL de base de votre client compatible OpenAI et utilisez le jeton comme clé API.

```sh
curl http://localhost:3000/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer YOUR_TOKEN' \
  -d '{"model": "gpt-4o", "messages": [{"role": "user", "content": "Hello!"}]}'
```

## Documentation

- [Développement des interfaces Web](web/README.md)
- [Confidentialité du compte, mémoire et suppression des données](docs/privacy.md)

## Développement

- Vérifiez les types de l’application modifiée avec `npm run typecheck --prefix web/studio` ou `npm run typecheck --prefix web/admin`. Reconstruisez les deux applications avant de compiler un binaire intégrant les dernières ressources.
- Pour les modifications du serveur, lancez `go test ./...`.

Signalez les problèmes et proposez des modifications dans le [suivi de ce dépôt](https://github.com/InfinRatio/a1o-platform/issues).

## Origine et licences

A1O Platform est dérivé de [One API](https://github.com/songquanpeng/one-api), copyright © 2023 JustSong et les autres contributeurs. La licence MIT et la notice amont sont conservées dans [`LICENSE.upstream`](LICENSE.upstream). Les modifications originales d’A1O Platform sont distribuées sous [licence GNU Affero General Public v3.0 (AGPL-3.0)](LICENSE). L’attribution et la portée sont détaillées dans [`NOTICE`](NOTICE). Les mentions de licence propres aux fichiers et aux dépendances tierces restent applicables.
