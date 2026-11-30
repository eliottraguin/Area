# Expo, Gradle et APK Android

## Respecter la chaîne de compilation du projet

- Vérifier le gestionnaire, le SDK Expo, les versions compatibles Node, JDK et Android SDK, le Gradle Wrapper, la variante attendue et les scripts de CI. Utiliser le lockfile et la configuration du client. Vérifier si android/ est versionné ou généré avant de toucher à la configuration native.
- Préférer les réglages Expo et les plugins de configuration déjà utilisés lorsque le projet génère android/. Si un prebuild est nécessaire, utiliser la procédure prévue et examiner les fichiers générés. Éviter une régénération qui écrase des modifications natives légitimes.
- Distinguer Expo Go, le build de développement et l’APK autonome de démonstration. Un changement de dépendance native, de permissions ou de schéma de redirection peut nécessiter une nouvelle compilation. Pour reproduire un déploiement, exécuter le script Gradle/Compose/CI prévu par AREA et vérifier l’APK livré et sa variante.
- Garder le keystore, les mots de passe et les secrets hors du dépôt et du bundle. Utiliser le mécanisme de signature injectée prévu par la CI. Documenter les JDK/SDK, l’outil de signature, les commandes et le chemin de l’artefact avec le niveau de détail nécessaire au projet.

## Valider l’artefact installé

1. Suivre la procédure depuis un checkout propre. Lorsque la livraison Android est modifiée, vérifier que les bons fichiers sont générés et qu’un APK installable est produit.
2. Installer l’APK sur un émulateur ou un appareil compatible, par exemple avec adb install. Ouvrir l’application, saisir l’adresse réelle du serveur de test et exercer le scénario modifié. Pour un APK autonome, vérifier le démarrage sans serveur Metro.
3. Pour diagnostiquer un échec, distinguer résolution de dépendances, compilation, signature, installation, démarrage et configuration réseau. Lire l’erreur Gradle ou les logs Android en protégeant les données sensibles.
4. Signaler les limites quand seul un test JavaScript, un export ou un build de développement a été exécuté. Identifier ce qui reste à vérifier sur l’artefact de livraison.

- [Expo · Configuration locale Android](https://docs.expo.dev/get-started/set-up-your-environment/)
- [Expo · APK installables](https://docs.expo.dev/build-reference/apk/)
- [Android · adb](https://developer.android.com/tools/adb)
