# OpenAPI, réseau et sessions Android

## Configurer et joindre l’API

- Identifier le client généré, la spec et la commande de génération réellement utilisés. Si le paquet partagé est présent, réutiliser ses types et opérations. Respecter les méthodes, chemins, statuts, schémas d’erreur et réponses sans corps. Garder les mocks alignés sur le contrat et distinguer un test avec mock d’une intégration réelle.
- Permettre de saisir et modifier l’adresse de l’API. Normaliser et valider l’URL et son éventuel préfixe. Appliquer la politique de transport du projet et réserver les exceptions HTTP aux configurations de test autorisées. Vérifier l’URL finale sans afficher de jeton ou de paramètre sensible.
- Sur l’émulateur Android Studio, 10.0.2.2 désigne l’interface de boucle locale de la machine hôte. Sur téléphone, tester une adresse du réseau joignable ou l’URL HTTPS de déploiement. Vérifier le port publié, les règles réseau et le chemin de l’API avant de conclure à un problème du client.
- Distinguer panne réseau, délai dépassé, erreur HTTP et réponse illisible. Mapper les erreurs attendues à des messages localisés. Une erreur de passerelle ou une réponse HTML peut révéler une base URL ou un préfixe incorrect.

## Isoler l’identité et les données

- Associer sessions, caches et requêtes au serveur normalisé et au compte. En cas de changement de serveur ou de déconnexion, retirer les autorisations précédentes, vider ou isoler les données privées et annuler les requêtes ou ignorer leurs réponses. Exiger une session adaptée à la nouvelle cible avant un appel protégé.
- Suivre le transport de session du backend Go d’AREA. Persister les éléments nécessaires avec le stockage sécurisé du projet, par exemple Expo SecureStore. Traiter restauration, données manquantes, déconnexion et expiration. Empêcher les boucles de relance ou de navigation quand plusieurs requêtes constatent la fin de session.
- Distinguer l’identité de connexion AREA et l’autorisation d’un service externe. Si OIDC est au périmètre, reprendre le schéma de redirection et les règles backend, notamment PKCE selon le flux choisi. Vérifier le retour dans un build Expo de développement adapté, avec les cas réussite, annulation et refus. Garder les secrets de serveur hors de l’application et de sa configuration publique.

- [Android · Adresses réseau de l’émulateur](https://developer.android.com/studio/run/emulator-networking-address)
- [Expo · Authentification](https://docs.expo.dev/guides/authentication/)
- [Expo · SecureStore](https://docs.expo.dev/versions/latest/sdk/securestore/)
- [openapi-fetch](https://openapi-ts.dev/openapi-fetch/)
