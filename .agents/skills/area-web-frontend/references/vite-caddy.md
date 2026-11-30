# Vite, Caddy et Docker Compose

## Développement

- Identifier le gestionnaire, le workspace et les scripts exacts dans les manifestes et le lockfile. L’architecture prévoit pnpm workspaces. Si le workspace et le script existent, lancer par exemple `pnpm --filter <nom-du-paquet-web> run dev` depuis la racine.
- Si Vite tourne dans un conteneur, vérifier l’interface d’écoute et le port publié. N’élargir l’écoute qu’au besoin du développement. Pour un problème de HMR derrière un proxy, vérifier d’abord la configuration en place, le port et le passage des WebSockets.
- En développement, aligner la base URL du client et le proxy Vite sur le chemin exposé en production. La cible du proxy doit être joignable depuis le processus Vite. Une adresse DNS interne à Compose est utilisable par un service du réseau, tandis que le navigateur utilise une adresse qu’il peut résoudre, souvent un chemin de même origine comme `/api`.
- Vérifier le préfixe public et le chemin attendu par Go/Chi avant de toucher à la réécriture du proxy. Contrôler une requête qui aboutit et la réponse d’une route API inexistante. Ne pas assouplir les restrictions d’hôte ou de CORS pour masquer une erreur de routage.

## Production

- Suivre la configuration web du dépôt. L’architecture prévoit un build statique Vite et l’image `area-web`, servie avec Caddy derrière la configuration Compose du projet. Lancer le script de build du paquet, vérifier `build.outDir` si redéfini (Vite utilise sinon `dist/`) puis servir ces fichiers via la configuration de production. Réserver `vite dev` au développement et `vite preview` à l’aperçu local du build.
- Conserver la séparation des routes API et du repli de la SPA. Faire passer les chemins API et les autres endpoints explicites du projet avant le repli vers `index.html`. Vérifier aussi le chemin `/api` lui-même si le projet l’expose. Le proxy Caddy doit conserver ou retirer le préfixe conformément au contrat. Pour les fichiers JavaScript et CSS, vérifier le bon type de contenu et une réponse d’erreur pour un asset absent.
- Si l’application est servie sous un sous-chemin, aligner `base` dans Vite, la base du routeur et le chemin servi par Caddy. S’en tenir aux paramètres existants pour un déploiement à la racine.
- Considérer toute variable exposée par `VITE_*` comme publique. Vite remplace les variables utilisées côté client au build. Changer une variable Compose après compilation ne réécrit pas les fichiers statiques. Utiliser les chemins relatifs quand l’architecture prévue s’y prête et suivre le mécanisme de configuration publique déjà prévu.

## Vérifier le résultat servi

1. Compiler le paquet web avec son script réel. Pour un changement touchant le service web ou le Dockerfile, construire et lancer le service à partir des entrées Compose du dépôt lorsque l’environnement le permet.
2. Ouvrir la page d’accueil et ouvrir puis recharger une route SPA imbriquée sur l’origine servie. Contrôler les assets de la page, leur type de contenu et les erreurs de console.
3. Appeler une route API réelle puis une route API absente ou un cas d’erreur connu. Vérifier les statuts et le type de réponse. Une réponse HTML contenant le shell de la SPA sur ce préfixe indique une erreur de routage.
4. Si l’environnement ne permet qu’un aperçu local, distinguer la validation du build de celle de l’intégration Caddy. Reporter la commande exécutée et le parcours réellement testé.

- [Vite — Déploiement statique](https://vite.dev/guide/static-deploy.html)
- [Vite — Variables et modes](https://vite.dev/guide/env-and-mode)
- [Caddy — Routage des SPA](https://caddyserver.com/docs/caddyfile/patterns#single-page-apps-spas)
