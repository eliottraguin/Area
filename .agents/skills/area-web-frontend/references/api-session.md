# OpenAPI et session navigateur

## Client et contrat

- Consulter les opérations OpenAPI et le client disponible sur la branche de travail. L’architecture prévoit `packages/api-client/` avec `openapi-typescript` et `openapi-fetch`, et `packages/i18n/` avec i18next. Vérifier les noms, scripts et imports dans les manifestes avant de les utiliser.
- Réutiliser les opérations typées, leurs modèles d’erreur et la procédure de génération du dépôt. Traiter les champs facultatifs ou nuls, la pagination et les statuts selon le contrat. Garder les modèles de transport et le brouillon de l’interface distincts lorsqu’ils ont des formes différentes.
- Signaler une route ou une opération manquante avec le besoin exact. Lorsque des réponses simulées sont nécessaires à un test ou à une démo demandée, les isoler et annoncer explicitement leur usage.
- Limiter les mutations à l’intention de l’utilisateur. Suivre la stratégie de rafraîchissement du projet. Après un échec, conserver le brouillon et afficher un retour exploitable. Pour une exécution acceptée en asynchrone, afficher son état selon la réponse serveur et actualiser selon l’API disponible. Un statut `202` signifie que la demande a été acceptée.

## Session et connexions

- Suivre le flux de connexion, de déconnexion et d’expiration réellement branché sur l’API. L’architecture décrit des sessions opaques côté serveur et des flux OAuth/OIDC. Déduire le transport de session, les callbacks et les règles de redirection du contrat et du code actuels, en distinguant les prototypes.
- Distinguer absence ou expiration de session, accès refusé et panne réseau selon les réponses et le flux réels. Éviter les boucles de redirection et limiter une éventuelle destination de retour aux chemins autorisés par l’application.
- Laisser les autorisations et les règles métier au serveur. Considérer une garde de navigation comme une aide à l’interface. Suivre la convention de session du client existant et garder les secrets OAuth hors du navigateur, des configurations publiques, des URL applicatives, des logs et des fixtures partagées. Éviter de persister des jetons de session dans `localStorage` ou `sessionStorage`.
- Lors d’une connexion à un fournisseur, utiliser le flux prévu par l’API et ses états de retour. Afficher l’état de la connexion renvoyé par le serveur. Vérifier la réussite, l’annulation ou l’erreur, puis le retour vers la page appropriée.

## Vérifications ciblées

Tester les statuts réellement décrits par l’opération et le comportement de la vue. Pour une édition, vérifier au minimum la réponse acceptée, un rejet exploitable, l’absence de double envoi et le maintien des saisies après un échec. Pour un écran privé, vérifier l’accès direct avec et sans session ainsi que l’expiration pendant une action.
