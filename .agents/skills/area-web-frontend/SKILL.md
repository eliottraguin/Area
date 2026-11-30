---
name: area-web-frontend
description: Développer, corriger et relire le client web d’AREA, une SPA en React, TypeScript et Vite. Utiliser pour les pages, les composants, la navigation, le builder d’automatisations, l’accessibilité, l’intégration de l’API OpenAPI et de l’authentification côté navigateur, ainsi que le build Vite et le service des fichiers statiques avec Caddy et Docker Compose. Périmètre web uniquement.
---

# Frontend web AREA

Intervenir sur le client dans `web/`, ses intégrations côté navigateur et la configuration dédiée à sa compilation ou au service de ses fichiers statiques. Consulter le contrat de l’API Go/Chi et les paquets partagés pour intégrer le web. Limiter les modifications à la demande web. Exclure React Native, Expo, le backend Go, le worker et la base de données.

## Lire avant de modifier

1. Lire les consignes du dépôt, puis `docs/technical_choices/architecture-choice.md` si présent. Les sections 7.5, 7.6 et 7.8 décrivent le monorepo, le client web et le déploiement. Utiliser les ADR et les choix validés de la branche de travail pour vérifier les décisions.
2. Repérer le point d’entrée réel, le manifeste de l’application, le lockfile, la configuration Vite et les scripts disponibles. Partir d’un écran, d’une route ou d’un test comparable pour suivre les conventions locales. Lire le contrat OpenAPI si le changement touche le réseau.
3. Distinguer une convention documentée d’un composant déjà implémenté. Si la tâche demande d’initialiser un élément absent, partir des choix validés et créer uniquement le nécessaire. Si une intégration attend un contrat indisponible, identifier ce qui manque et avancer sur les parties web vérifiables.

## Développer et corriger

- Faire passer le changement par un point d’entrée utilisé par l’application. Réutiliser les composants, styles, mécanismes de navigation et conventions TypeScript existants. Garder l’état au niveau où il est utilisé et centraliser les appels HTTP dans le client du projet.
- Prévoir les états utiles au parcours, notamment chargement, erreur, accès refusé, résultat vide et confirmation. Conserver les saisies lors des échecs récupérables et empêcher les soumissions multiples lorsqu’une mutation est en cours.
- Utiliser HTML sémantique, libellés, navigation au clavier et styles visibles au focus. Conserver les textes traduisibles dans les catalogues du projet et vérifier le rendu à faible largeur.
- Pour chaque appel réseau, relever la méthode, le chemin, le schéma, les statuts attendus et l’authentification. Alimenter le parcours avec les données et le modèle d’état du serveur. Respecter les variantes et la compatibilité des données existantes.
- Faire une modification proportionnée à la demande. Utiliser le routeur, les outils de données, les styles et les outils de test déjà en place. Documenter une dépendance supplémentaire lorsque la tâche la rend nécessaire.

## Vérifier et relire

- Exécuter les scripts disponibles pour le périmètre touché. Vérifier la compilation de production, le lint et le contrôle TypeScript selon les scripts du dépôt. Exécuter les tests pertinents, couvrir la régression qui motive la demande et jouer le parcours dans un navigateur si disponible.
- Pour le routage ou le service web, ouvrir une URL imbriquée directement, la recharger, contrôler un asset du build et vérifier qu’une requête vers `/api` reçoit la réponse de l’API. Pour une intégration d’authentification, vérifier aussi l’expiration de session et le retour utilisateur selon le flux réel.
- En revue, traiter en premier les régressions fonctionnelles, les écarts de contrat, l’accessibilité et les erreurs entre développement et production. Donner une localisation fichier/ligne, l’impact concret et une correction ciblée. Distinguer les résultats constatés des vérifications qui restent à faire.

## Références à lire selon la tâche

- [React, interface et builder AREA](references/react-interface.md) pour les composants, formulaires, parcours du builder, i18n et WCAG AA.
- [OpenAPI et session navigateur](references/api-session.md) pour le client généré, l’authentification, les mutations et les états réseau.
- [Vite, Caddy et Docker Compose](references/vite-caddy.md) pour le développement local, le build et la validation de la SPA sur le serveur.
