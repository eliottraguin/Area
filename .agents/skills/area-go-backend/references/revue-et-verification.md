# Revue, tests et livraison du backend

## Examiner le comportement qui change

| Axe | Vérifier selon le diff |
|---|---|
| API | Routes montées, middlewares, autorisations, erreur JSON et conformité des réponses à OpenAPI. |
| Données | Portée des lectures, contraintes, concurrence, atomicité entre écritures et file, compatibilité du schéma et des données existantes. |
| Worker et moteur | Déduplication, contexte, checkpoints, délais, statut du run, reprises et effets externes en cas de retry. |
| Exploitation | Configuration des rôles, migrations, démarrage et arrêt, visibilité de l’état, reproductibilité du build et traces sans secrets. |

- Prioriser les constats qui affectent le produit. Pour chacun, indiquer gravité, fichier et ligne, conditions, impact et correction. Pour un risque conditionnel, préciser la preuve à chercher. Limiter le verdict au diff examiné.
- Exemple : une route renvoie 202 avant un commit en échec. Le client voit une acceptation, alors que le run et le job peuvent manquer. Vérifier le retour d’erreur sur le routeur et l’absence de job après rollback en base de test.

## Tester à la bonne frontière

1. Lire les scripts du dépôt et exécuter gofmt sur les fichiers Go touchés, les tests du module, ainsi que le linter configuré ou go vet. Employer go test -race lorsque le changement porte sur l’état partagé et que l’environnement le permet.
2. Tester les règles de workflow en unitaire, les échanges sur Chi avec httptest, les transactions et migrations sur PostgreSQL, les scénarios de reprise avec River. Utiliser les tests existants et ajouter un cas de régression lorsqu’une preuve manque.
3. Pour un changement transversal, passer par une entrée réelle : créer un workflow, recevoir un événement, valider le commit, observer le job et lire le statut. Rejouer le cas d’échec que le diff peut introduire et vérifier les effets persistés.

## Déployer les rôles de façon reproductible

- Suivre Compose et la CI du dépôt. Construire l’image serveur de la version et la démarrer dans les rôles api et worker. Vérifier le rôle de migration préalable et le routage exposé par Caddy lorsque ces éléments sont concernés. Vérifier la compatibilité avec l’image précédente si le déploiement est réversible.
- Pour les tâches de santé, de version ou de livraison, vérifier les dépendances une par une : PostgreSQL, worker ou hooks, fournisseurs d’identité selon les critères retenus. Borner les sondes et exclure les données sensibles. Comparer la version attendue et l’état réellement déployé avant de confirmer une livraison.
- Présenter les commandes exécutées, les observations et ce qui reste à vérifier. Identifier un projet uniquement au stade de prototype si le point d’entrée produit n’existe pas encore.
