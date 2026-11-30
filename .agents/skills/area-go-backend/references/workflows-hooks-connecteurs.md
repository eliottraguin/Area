# Workflows, hooks et connecteurs

## Définir et exécuter un workflow

- Valider les règles d’AREA au moment de l’enregistrement : un déclencheur, une séquence de réactions, au plus une condition à deux branches terminales, sans imbrication ni fusion. Laisser varier le nombre de réactions. Appliquer la politique du projet sur les branches vides.
- Déclarer les sorties des nœuds. Vérifier qu’une référence vise une sortie déclarée et accessible sur le trajet d’exécution. Résoudre les valeurs comme des données. Définir le comportement en cas de valeur absente, de type invalide ou d’échec d’une étape.
- Réutiliser les types et le registre de connecteurs. Générer le catalogue à partir de ces métadonnées, par exemple pour about.json si ce chemin est retenu. Conserver un identifiant stable par connecteur et décrire ses paramètres, sorties et autorisations.

## Détecter les événements et appeler les services

- Pour un webhook, vérifier l’origine avec le mécanisme du fournisseur, valider le type d’événement et retrouver les workflows concernés. Pour le polling, persister le curseur par déclencheur, tenir compte de la pagination et limiter les appels selon le quota. Faire converger les deux modes vers la même déduplication transactionnelle.
- Choisir une identité d’événement stable dans sa portée fournisseur et workflow. Enregistrer l’événement, le run et le job ensemble selon le modèle du projet. N’avancer le curseur qu’à partir d’un état durable, afin qu’une reprise permette d’observer les événements encore à traiter.
- Garder les jetons et paramètres privés à la frontière du connecteur. Appliquer les permissions nécessaires, des délais et limites de réponse, puis traduire l’erreur du fournisseur pour le moteur. Traiter les quotas et les échecs temporaires en cohérence avec la politique de relance. Encadrer les destinations sortantes selon la politique du projet.
- Vérifier le chemin complet sur un compte et un environnement de test autorisés. Simuler les cas de réponse tardive, erreur, doublon et perte de connexion. Comparer les vrais statuts et sorties exposés aux clients avec le contrat.
