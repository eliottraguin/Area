# PostgreSQL et migrations

## Modèle de données

- Prendre PostgreSQL comme source des données persistantes. Reprendre le schéma et la version réellement utilisés. Le document d’architecture cible PostgreSQL 18 et décrit des POC sur PostgreSQL 17. Vérifier la version de Compose avant d’utiliser une fonctionnalité spécifique.
- Modéliser comptes, abonnements, workflows et exécutions avec les relations, clés et contraintes adaptées. Utiliser JSONB pour les définitions ou paramètres variables quand le modèle le prévoit. Documenter le format et la lecture des données des versions antérieures.
- Donner à chaque module la responsabilité de ses tables. Passer par son interface lorsqu’un autre module a besoin de données ou d’une action. Protéger les lectures et mutations privées avec des requêtes qui tiennent compte de l’identité et de la ressource.

## Écrire SQL et Go avec pgx

- Réutiliser le pool pgx du processus. Paramétrer les requêtes, passer le contexte et traiter explicitement l’absence de ligne, les conflits attendus et les erreurs de lecture. Fermer les rows et contrôler leur erreur. Préférer une contrainte unique ou une opération atomique pour un invariant qui doit tenir sous concurrence.
- Mettre les opérations indissociables sur le même handle de transaction, y compris l’insertion River avec InsertTx. Prévoir le rollback même après annulation du contexte de requête et vérifier le résultat du commit. Si l’issue du commit est incertaine, traiter une nouvelle tentative via un identifiant stable ou le mécanisme de déduplication prévu.
- Faire une transaction courte. Quand le protocole impose de coordonner un rafraîchissement de jeton entre plusieurs workers, suivre le verrouillage ou la réservation retenue et borner l’appel distant. Définir les conditions d’échec et de reprise.
- Écrire les requêtes dans la source prévue. Si sqlc est adopté, modifier ses fichiers SQL, puis régénérer avec la commande du dépôt. Vérifier les index utiles à partir des accès réels avant d’en ajouter.

## Faire évoluer et vérifier le schéma

- Utiliser l’outil de migration retenu, par exemple Goose ou golang-migrate selon le dépôt. Préserver les données existantes. Pour un déploiement avec rollback, prévoir une migration compatible avec les versions concernées : étendre, migrer les données, puis supprimer lors d’une livraison ultérieure. Vérifier les privilèges du rôle d’exécution et du rôle de migration.
- Exécuter les migrations sur une base de test vide et sur un état représentatif avant changement. Pour une nouvelle contrainte ou transaction, vérifier avec PostgreSQL réel, y compris concurrence et rollback si pertinents.
- Pour une sauvegarde ou une restauration, tenir compte des données sensibles et des jobs River inclus dans la base. Vérifier la récupération en environnement isolé et prévoir l’état des jobs susceptibles de repartir ainsi que la politique de rétention.

- [ADR persistance d’AREA](https://github.com/eliottraguin/Area/blob/main/docs/adr/0002-persistence-engine.md)
- [pgxpool](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool)
