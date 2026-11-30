# Worker asynchrone Go avec River

## Câbler les rôles

- Identifier la configuration du client River côté producteur et celle du worker. Enregistrer les types de jobs et les workers au démarrage, configurer les files, capacités et délais via les mécanismes du dépôt. Utiliser des arguments typés, stables et réduits aux identifiants utiles. Vérifier le décodage des jobs déjà en attente lorsqu’un format évolue.
- Lorsqu’un run doit exister avec son job, enregistrer l’événement ou le run, la déduplication et InsertTx dans la même transaction. Une fois le commit confirmé, rendre l’état d’acceptation visible. Vérifier que le rollback laisse absents les enregistrements dépendants et que le conflit de déduplication ne crée pas un nouveau run.
- Appliquer le cycle de vie du processus worker. Démarrer River, cesser la consommation avec un délai borné à l’arrêt et fermer les dépendances ensuite. Utiliser le contexte du job. Pour les tâches périodiques, vérifier la stratégie de River et les garanties d’unicité qui restent à faire respecter par le produit.

## Exécuter, reprendre et rejouer

- Charger l’état requis par identifiant et respecter la version du workflow attendue pour le run. Définir le sort d’un workflow désactivé après sa mise en file. Enregistrer les étapes terminées, puis reprendre au checkpoint suivant selon le modèle retenu.
- Distinguer unicité du job et idempotence d’une réaction. Après un timeout ou un crash, une action distante peut déjà avoir eu lieu. Utiliser une clé d’idempotence prise en charge par le fournisseur ou une réconciliation. Documenter une stratégie conservatrice pour les résultats incertains.
- Classer les erreurs, borner les retries et documenter les délais. Rendre les échecs et les tentatives visibles. Pour le rejeu de jobs épuisés, utiliser le mécanisme River retenu, conserver le lien au run d’origine et vérifier les droits et la reprise.
- Tester un worker arrêté pendant l’insertion, la reprise au redémarrage, l’arrêt avec un job en cours, les livraisons répétées et les effets distants simulés selon le changement. Distinguer les jobs en attente des jobs interrompus et vérifier les délais observés avant de les documenter.

- [River · Insertion transactionnelle](https://riverqueue.com/docs/transactional-enqueueing)
- [River · Retries](https://riverqueue.com/docs/job-retries)
