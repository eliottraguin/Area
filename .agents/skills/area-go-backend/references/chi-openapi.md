# Serveur Go, Chi et OpenAPI

## Mettre en place ou modifier une route

- Réutiliser le constructeur du routeur Chi du produit et enregistrer la méthode, le chemin et les groupes au bon endroit. Appliquer les middlewares au bon périmètre : identification, droits d’accès, journaux et délais selon les conventions. Configurer les limites et l’arrêt propre du serveur dans le point d’entrée.
- Utiliser des structures Go dédiées aux échanges HTTP. Décoder le JSON avec une taille bornée et distinguer corps mal formé, données invalides et refus métier selon le contrat. Vérifier les paramètres avec les types et limites attendus. Appliquer le traitement des champs inconnus prévu par le contrat.
- Garder le handler concentré sur la requête, le contrôle d’accès, l’appel au service et la réponse. Déterminer le propriétaire depuis l’identité vérifiée. Valider les invariants dans le module métier. Traduire les erreurs de domaine en statuts et corps JSON cohérents, y compris les refus émis par les middlewares.
- Renvoyer le statut, le type de contenu et la structure annoncés. Quand une opération enfile un run, envoyer le statut d’acceptation prévu, par exemple 202, après le commit. Donner au client la référence du run si le contrat le prévoit. Garder les causes internes dans des traces appropriées.

## Entretenir un contrat OpenAPI

- Identifier le fichier source et la procédure de publication du dépôt. Si l’équipe n’a pas encore fixé cette procédure, partir d’un fichier openapi.yaml versionné et garder les implémentations sur Chi. Utiliser oapi-codegen, une UI de documentation ou d’autres outils seulement selon les choix du projet.
- Décrire paramètres, corps, authentification, statuts, types de contenu et schémas de réponse, erreurs comprises. Servir la spec et une documentation consultable aux chemins documentés. Pour un changement incompatible, identifier les appels des clients concernés et coordonner les modifications.
- Tester la route montée sur le vrai routeur Chi avec net/http/httptest. Utiliser la suite de contrat, par exemple kin-openapi s’il est retenu, pour comparer des réponses effectives à la spec. Vérifier les erreurs de validation, d’authentification et d’autorisation qui concernent la route. Utiliser une divergence volontaire de statut ou de corps dans un test local pour vérifier que le contrôle échoue.
- Pour POST /workflows, essayer la création authentifiée, un body invalide et un refus métier. Vérifier que le catalogue et les modèles utilisés par le client correspondent à ceux que sert l’API.

- [Chi](https://github.com/go-chi/chi)
- [Tests HTTP en Go](https://pkg.go.dev/net/http/httptest)
- [kin-openapi](https://github.com/getkin/kin-openapi)
