# NoEMR Canonical Tag Reference v2.5

## Overview

This document defines the complete NoEMR canonical ontology: ~1,040 tags organized by axis (the prefix of each tag). Tags are the primary mechanism for:
- Semantic classification during extraction
- Efficient filtering during retrieval

"Canonical" in this file's name means source of truth: `tags.json` is generated from it. It is not the canonical fact model, which is the shape of a fact (`docs/data-model/ENVELOPE.md`). See `docs/design.md`, section 6.

## Tag Naming Conventions

- ALL_CAPS with underscores
- Prefix indicates axis: `FACT_`, `ORGAN_`, `MEDCLASS_`, `COND_`, `SYMPTOM_`, etc.
- Hierarchical relationships via `parent_tags` field, not in tag name

---

## Axis 1: FACT_TYPE (Domain)

Primary classification of what kind of clinical entity this fact represents.

| Tag ID | Display Name | Definition | Examples |
|--------|--------------|------------|----------|
| FACT_MEDICATION | Medication | Drug orders, prescriptions, administrations | Metformin 500mg BID, Lisinopril 10mg daily |
| FACT_CONDITION | Condition | Diagnoses, diseases, medical problems | Type 2 diabetes, Hypertension, COPD |
| FACT_SYMPTOM | Symptom | Patient-reported symptoms and complaints | Chest pain, Shortness of breath, Fatigue |
| FACT_PROCEDURE | Procedure | Surgeries, interventions, diagnostic procedures | Appendectomy, Colonoscopy, CT scan |
| FACT_LAB | Laboratory | Lab test results with values | Creatinine 1.2 mg/dL, HbA1c 7.2% |
| FACT_VITAL | Vital Sign | Physiological measurements | BP 140/90, HR 72, Temp 98.6°F |
| FACT_OBSERVATION | Observation | Clinical observations not elsewhere classified | Patient appears well-nourished |
| FACT_IMAGING_REPORT | Imaging Report | Radiology, pathology report findings | Chest X-ray shows consolidation |
| FACT_ALLERGY | Allergy | Allergies and adverse reactions | Penicillin allergy - rash |
| FACT_IMMUNIZATION | Immunization | Vaccines administered | Influenza vaccine 2024 |
| FACT_ENCOUNTER | Encounter | Visits, hospitalizations, care events | ER visit 1/15/2025 |
| FACT_INSTRUCTION | Instruction | Care plans, patient instructions, orders | Low sodium diet, Follow up in 2 weeks |
| FACT_DEVICE | Device | Implants, prosthetics, medical devices | Pacemaker, Insulin pump |
| FACT_SOCIAL_HISTORY | Social History | Lifestyle factors, habits | Smoking 1 pack/day x 20 years |
| FACT_FAMILY_HISTORY | Family History | Family medical history | Father: MI at age 55 |
| FACT_FUNCTIONAL_STATUS | Functional Status | ADLs, mobility, cognitive status | Independent with ADLs |

---

## Axis 2: ORGAN_SYSTEM (Anatomical/Physiological)

Maps facts to body systems. Facts can have multiple organ tags.

| Tag ID | Display Name | Definition | Includes |
|--------|--------------|------------|----------|
| ORGAN_GENERAL | General | Systemic, whole-body, constitutional | Fever, fatigue, weight changes |
| ORGAN_CARDIAC | Cardiac | Heart and cardiac function | CHF, MI, arrhythmias, murmurs |
| ORGAN_VASCULAR | Vascular | Blood vessels, peripheral circulation | DVT, PAD, varicose veins |
| ORGAN_RESPIRATORY | Respiratory | Lungs and airways | Asthma, COPD, pneumonia |
| ORGAN_GI | Gastrointestinal | Stomach, intestines, digestive | GERD, IBD, constipation |
| ORGAN_HEPATIC | Hepatic | Liver and biliary | Cirrhosis, hepatitis, gallstones |
| ORGAN_PANCREATIC | Pancreatic | Pancreas | Pancreatitis, pancreatic cancer |
| ORGAN_RENAL | Renal | Kidneys | CKD, AKI, nephrolithiasis |
| ORGAN_GU | Genitourinary | Bladder, urethra, genitals | UTI, BPH, incontinence |
| ORGAN_ENDOCRINE | Endocrine | Hormonal systems | Diabetes, thyroid, adrenal |
| ORGAN_HEME | Hematologic | Blood and lymph | Anemia, leukemia, lymphoma |
| ORGAN_NEURO | Neurological | Brain, nerves, spinal cord | Stroke, neuropathy, seizures |
| ORGAN_PSYCH | Psychiatric | Mental health | Depression, anxiety, psychosis |
| ORGAN_MSK | Musculoskeletal | Bones, joints, muscles | Arthritis, fractures, back pain |
| ORGAN_DERM | Dermatologic | Skin, hair, nails | Rash, eczema, psoriasis |
| ORGAN_ENT | ENT | Ear, nose, throat | Otitis, sinusitis, pharyngitis |
| ORGAN_OPHTHALMIC | Ophthalmic | Eyes and vision | Glaucoma, cataracts, retinopathy |
| ORGAN_IMMUNE | Immunologic | Immune system | Autoimmune, immunodeficiency |
| ORGAN_ALLERGY | Allergic | Allergic conditions | Allergic rhinitis, anaphylaxis |
| ORGAN_INFECTIOUS | Infectious | Infections by site/organism | Sepsis, cellulitis, TB |
| ORGAN_REPRODUCTIVE | Reproductive | Reproductive organs | Menstrual disorders, infertility |
| ORGAN_PREGNANCY | Pregnancy | Pregnancy-related | Gestational diabetes, preeclampsia |
| ORGAN_ONCOLOGIC | Oncologic | Cancer-related | Primary tumors, metastases |
| ORGAN_NUTRITIONAL | Nutritional | Nutrition and metabolism | Malnutrition, obesity, vitamin deficiency |

---

## Axis 3: ASSERTION (Clinical Status)

Critical for parsing clinical notes where providers mention things to rule out, deny, or suspect.

Polarity is not carried by these tags alone: every fact has an `assertion` field (present | absent | possible | unknown) in its envelope (docs/data-model/ENVELOPE.md). These tags add nuance (history of, rule out, improving) and must agree with the field; contradictory tags reject the fact.

| Tag ID | Display Name | Definition | Example Text |
|--------|--------------|------------|--------------|
| ASSERT_PRESENT | Present | Currently exists or is confirmed | "Patient has diabetes" |
| ASSERT_NEGATED | Negated | Explicitly denied or absent | "Denies chest pain", "No fever" |
| ASSERT_SUSPECTED | Suspected | Likely but not confirmed | "Probable pneumonia", "Suspected UTI" |
| ASSERT_RULE_OUT | Rule Out | Being investigated/excluded | "Rule out MI", "R/O PE" |
| ASSERT_HISTORY_OF | History Of | Past occurrence, may be resolved | "History of stroke", "PMH: appendectomy" |
| ASSERT_FAMILY_HISTORY | Family History | Present in family member | "Mother had breast cancer" |
| ASSERT_RISK_FOR | Risk For | At risk but not present | "At risk for falls" |
| ASSERT_UNKNOWN | Unknown | Cannot determine status | Insufficient information |
| ASSERT_RESOLVED | Resolved | Previously present, now resolved | "Pneumonia resolved" |
| ASSERT_IMPROVING | Improving | Getting better | "Wound healing well" |
| ASSERT_WORSENING | Worsening | Getting worse | "Increasing pain" |
| ASSERT_STABLE | Stable | Unchanged | "CHF stable on current regimen" |

---

## Axis 4: TEMPORALITY

| Tag ID | Display Name | Definition | Duration |
|--------|--------------|------------|----------|
| TEMP_ACUTE | Acute | Sudden onset, short duration | Days to weeks |
| TEMP_SUBACUTE | Subacute | Between acute and chronic | Weeks to months |
| TEMP_CHRONIC | Chronic | Long-standing, persistent | Months to years |
| TEMP_CURRENT | Current | Actively occurring now | Present |
| TEMP_RECENT | Recent | Recently occurred | Within past weeks |
| TEMP_PAST | Past | Historical, no longer active | Previous |
| TEMP_INTERMITTENT | Intermittent | Comes and goes | Variable |
| TEMP_PROGRESSIVE | Progressive | Gradually worsening over time | Variable |
| TEMP_EPISODIC | Episodic | Distinct episodes | Variable |
| TEMP_ONSET_SUDDEN | Sudden Onset | Started abruptly | Minutes to hours |
| TEMP_ONSET_GRADUAL | Gradual Onset | Started slowly | Days to weeks |
| TEMP_PERINATAL | Perinatal | Around time of birth | Birth ± 1 week |
| TEMP_CONGENITAL | Congenital | Present since birth | Birth |

---

## Axis 5: SEVERITY

| Tag ID | Display Name | Definition | Clinical Impact |
|--------|--------------|------------|-----------------|
| SEV_MINIMAL | Minimal | Very mild, barely noticeable | No functional impact |
| SEV_MILD | Mild | Minor symptoms/findings | Minimal functional impact |
| SEV_MODERATE | Moderate | Significant but manageable | Some functional impact |
| SEV_SEVERE | Severe | Serious, requires intervention | Major functional impact |
| SEV_CRITICAL | Critical | Life-threatening | Immediate intervention needed |
| SEV_UNKNOWN | Unknown | Severity not specified | Cannot determine |

---

## Axis 6: MEDICATION CLASSES (MEDCLASS_*)

### Antimicrobials

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_ANTIMICROBIAL | Antimicrobial | All anti-infective agents | — | — |
| MEDCLASS_ANTIBIOTIC | Antibiotic | Antibacterial agents | Amoxicillin, Ciprofloxacin | MEDCLASS_ANTIMICROBIAL |
| MEDCLASS_BETA_LACTAM | Beta-Lactam | Penicillins, cephalosporins, carbapenems | — | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_PENICILLIN | Penicillin | Penicillin-class antibiotics | Amoxicillin, Ampicillin, Penicillin V | MEDCLASS_BETA_LACTAM |
| MEDCLASS_AMINOPENICILLIN | Aminopenicillin | Amino-penicillins | Amoxicillin, Ampicillin | MEDCLASS_PENICILLIN |
| MEDCLASS_ANTISTAPHYLOCOCCAL_PENICILLIN | Antistaphylococcal Penicillin | Nafcillin, Oxacillin | Nafcillin, Oxacillin, Dicloxacillin | MEDCLASS_PENICILLIN |
| MEDCLASS_EXTENDED_SPECTRUM_PENICILLIN | Extended-Spectrum Penicillin | Piperacillin, Ticarcillin | Piperacillin-tazobactam | MEDCLASS_PENICILLIN |
| MEDCLASS_CEPHALOSPORIN | Cephalosporin | All cephalosporins | Cephalexin, Ceftriaxone | MEDCLASS_BETA_LACTAM |
| MEDCLASS_CEPHALOSPORIN_1GEN | 1st Gen Cephalosporin | First generation cephalosporins | Cephalexin, Cefazolin | MEDCLASS_CEPHALOSPORIN |
| MEDCLASS_CEPHALOSPORIN_2GEN | 2nd Gen Cephalosporin | Second generation cephalosporins | Cefuroxime, Cefaclor | MEDCLASS_CEPHALOSPORIN |
| MEDCLASS_CEPHALOSPORIN_3GEN | 3rd Gen Cephalosporin | Third generation cephalosporins | Ceftriaxone, Cefdinir | MEDCLASS_CEPHALOSPORIN |
| MEDCLASS_CEPHALOSPORIN_4GEN | 4th Gen Cephalosporin | Fourth generation cephalosporins | Cefepime | MEDCLASS_CEPHALOSPORIN |
| MEDCLASS_CEPHALOSPORIN_5GEN | 5th Gen Cephalosporin | Fifth generation cephalosporins | Ceftaroline | MEDCLASS_CEPHALOSPORIN |
| MEDCLASS_CARBAPENEM | Carbapenem | Carbapenem antibiotics | Meropenem, Imipenem, Ertapenem | MEDCLASS_BETA_LACTAM |
| MEDCLASS_MONOBACTAM | Monobactam | Monobactam antibiotics | Aztreonam | MEDCLASS_BETA_LACTAM |
| MEDCLASS_QUINOLONE | Quinolone/Fluoroquinolone | Fluoroquinolone antibiotics | Ciprofloxacin, Levofloxacin, Moxifloxacin | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_MACROLIDE | Macrolide | Macrolide antibiotics | Azithromycin, Clarithromycin, Erythromycin | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_TETRACYCLINE | Tetracycline | Tetracycline-class antibiotics | Doxycycline, Minocycline, Tetracycline | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_AMINOGLYCOSIDE | Aminoglycoside | Aminoglycoside antibiotics | Gentamicin, Tobramycin, Amikacin | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_GLYCOPEPTIDE | Glycopeptide | Vancomycin, Teicoplanin | Vancomycin | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_SULFONAMIDE | Sulfonamide | Sulfa antibiotics | Sulfamethoxazole-trimethoprim (Bactrim) | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_NITROIMIDAZOLE | Nitroimidazole | Metronidazole and related | Metronidazole (Flagyl) | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_LINCOSAMIDE | Lincosamide | Clindamycin and related | Clindamycin | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_OXAZOLIDINONE | Oxazolidinone | Linezolid and related | Linezolid, Tedizolid | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_LIPOPEPTIDE | Lipopeptide | Daptomycin | Daptomycin | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_NITROFURAN | Nitrofuran | Nitrofurantoin | Nitrofurantoin (Macrobid) | MEDCLASS_ANTIBIOTIC |
| MEDCLASS_ANTIVIRAL | Antiviral | Antiviral agents | Acyclovir, Oseltamivir, Valacyclovir | MEDCLASS_ANTIMICROBIAL |
| MEDCLASS_ANTIVIRAL_HERPES | Anti-Herpes | Herpes antivirals | Acyclovir, Valacyclovir, Famciclovir | MEDCLASS_ANTIVIRAL |
| MEDCLASS_ANTIVIRAL_INFLUENZA | Anti-Influenza | Influenza antivirals | Oseltamivir (Tamiflu), Zanamivir, Baloxavir | MEDCLASS_ANTIVIRAL |
| MEDCLASS_ANTIVIRAL_HIV | Antiretroviral | HIV antivirals | Tenofovir, Emtricitabine, Dolutegravir | MEDCLASS_ANTIVIRAL |
| MEDCLASS_ANTIVIRAL_HCV | Anti-HCV | Hepatitis C antivirals | Sofosbuvir, Ledipasvir, Glecaprevir | MEDCLASS_ANTIVIRAL |
| MEDCLASS_ANTIVIRAL_COVID | Anti-COVID | COVID-19 antivirals | Paxlovid, Remdesivir, Molnupiravir | MEDCLASS_ANTIVIRAL |
| MEDCLASS_ANTIFUNGAL | Antifungal | Antifungal agents | Fluconazole, Nystatin, Amphotericin B | MEDCLASS_ANTIMICROBIAL |
| MEDCLASS_ANTIFUNGAL_AZOLE | Azole Antifungal | Azole antifungals | Fluconazole, Itraconazole, Voriconazole | MEDCLASS_ANTIFUNGAL |
| MEDCLASS_ANTIFUNGAL_ECHINOCANDIN | Echinocandin | Echinocandin antifungals | Caspofungin, Micafungin | MEDCLASS_ANTIFUNGAL |
| MEDCLASS_ANTIFUNGAL_POLYENE | Polyene Antifungal | Amphotericin B, Nystatin | Amphotericin B, Nystatin | MEDCLASS_ANTIFUNGAL |
| MEDCLASS_ANTIPARASITIC | Antiparasitic | Antiparasitic agents | Ivermectin, Mebendazole, Metronidazole | MEDCLASS_ANTIMICROBIAL |
| MEDCLASS_ANTIMALARIAL | Antimalarial | Malaria treatment/prophylaxis | Hydroxychloroquine, Atovaquone, Mefloquine | MEDCLASS_ANTIPARASITIC |
| MEDCLASS_ARTEMISININ | Artemisinin | Artemisinin-based antimalarials, incl. combinations | Artemether-lumefantrine, Artesunate | MEDCLASS_ANTIMALARIAL |
| MEDCLASS_8_AMINOQUINOLINE | 8-Aminoquinoline | Antimalarials that cause haemolysis in G6PD deficiency | Primaquine, Tafenoquine | MEDCLASS_ANTIMALARIAL |
| MEDCLASS_ANTHELMINTIC | Anthelmintic | Deworming medicines | Albendazole, Mebendazole, Ivermectin, Praziquantel | MEDCLASS_ANTIPARASITIC |
| MEDCLASS_ANTITUBERCULAR | Antitubercular | Tuberculosis medicines | Isoniazid, Pyrazinamide, Ethambutol, Bedaquiline | MEDCLASS_ANTIMICROBIAL |
| MEDCLASS_RIFAMYCIN | Rifamycin | Rifamycins (strong enzyme inducers) | Rifampicin, Rifapentine, Rifabutin | MEDCLASS_ANTITUBERCULAR |
| MEDCLASS_ANTILEPROTIC | Antileprotic | Leprosy medicines | Dapsone, Clofazimine | MEDCLASS_ANTIMICROBIAL |

### Cardiovascular

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_CARDIOVASCULAR | Cardiovascular | All CV medications | — | — |
| MEDCLASS_ANTIHYPERTENSIVE | Antihypertensive | Blood pressure lowering | — | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_ACE_INHIBITOR | ACE Inhibitor | ACE inhibitors | Lisinopril, Enalapril, Ramipril | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_ARB | ARB | Angiotensin receptor blockers | Losartan, Valsartan, Olmesartan | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_ACE_ARB | ACE/ARB | Combined class reference | Lisinopril, Losartan | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_ARNI | ARNI | Sacubitril/valsartan | Entresto | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_BETA_BLOCKER | Beta Blocker | Beta-adrenergic blockers | Metoprolol, Carvedilol, Atenolol | MEDCLASS_ANTIHYPERTENSIVE, MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_BETA_BLOCKER_CARDIOSELECTIVE | Cardioselective Beta Blocker | Beta-1 selective | Metoprolol, Atenolol, Bisoprolol | MEDCLASS_BETA_BLOCKER |
| MEDCLASS_BETA_BLOCKER_NONSELECTIVE | Non-selective Beta Blocker | Non-selective beta blockers | Propranolol, Carvedilol, Labetalol | MEDCLASS_BETA_BLOCKER |
| MEDCLASS_CCB | Calcium Channel Blocker | Calcium channel blockers | Amlodipine, Diltiazem, Nifedipine | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_CCB_DIHYDROPYRIDINE | Dihydropyridine CCB | Vascular-selective CCBs | Amlodipine, Nifedipine, Felodipine | MEDCLASS_CCB |
| MEDCLASS_CCB_NONDIHYDROPYRIDINE | Non-dihydropyridine CCB | Cardiac-active CCBs | Diltiazem, Verapamil | MEDCLASS_CCB |
| MEDCLASS_DIURETIC | Diuretic | All diuretics | — | MEDCLASS_ANTIHYPERTENSIVE, MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_DIURETIC_THIAZIDE | Thiazide Diuretic | Thiazide/thiazide-like | Hydrochlorothiazide, Chlorthalidone | MEDCLASS_DIURETIC |
| MEDCLASS_DIURETIC_LOOP | Loop Diuretic | Loop diuretics | Furosemide, Bumetanide, Torsemide | MEDCLASS_DIURETIC |
| MEDCLASS_DIURETIC_POTASSIUM_SPARING | Potassium-Sparing Diuretic | K-sparing diuretics | Spironolactone, Eplerenone, Amiloride | MEDCLASS_DIURETIC |
| MEDCLASS_ALPHA_BLOCKER | Alpha Blocker | Alpha-adrenergic blockers | Prazosin, Doxazosin, Terazosin | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_CENTRAL_ALPHA_AGONIST | Central Alpha Agonist | Central acting agents | Clonidine, Methyldopa, Guanfacine | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_VASODILATOR_DIRECT | Direct Vasodilator | Direct vasodilators | Hydralazine, Minoxidil | MEDCLASS_ANTIHYPERTENSIVE |
| MEDCLASS_STATIN | Statin | HMG-CoA reductase inhibitors | Atorvastatin, Rosuvastatin, Simvastatin | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_STATIN_HIGH_INTENSITY | High-Intensity Statin | High-dose statins | Atorvastatin 40-80mg, Rosuvastatin 20-40mg | MEDCLASS_STATIN |
| MEDCLASS_STATIN_MODERATE_INTENSITY | Moderate-Intensity Statin | Moderate-dose statins | Atorvastatin 10-20mg, Simvastatin 20-40mg | MEDCLASS_STATIN |
| MEDCLASS_FIBRATE | Fibrate | Fibric acid derivatives | Fenofibrate, Gemfibrozil | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_EZETIMIBE | Ezetimibe | Cholesterol absorption inhibitor | Ezetimibe (Zetia) | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_PCSK9_INHIBITOR | PCSK9 Inhibitor | PCSK9 inhibitors | Alirocumab, Evolocumab | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_OMEGA3 | Omega-3 Fatty Acids | Prescription omega-3s | Icosapent ethyl (Vascepa), Lovaza | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_ANTIPLATELET | Antiplatelet | Platelet inhibitors | Aspirin, Clopidogrel, Ticagrelor | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_ANTIPLATELET_ASPIRIN | Aspirin | Aspirin for CV | Aspirin 81mg, Aspirin 325mg | MEDCLASS_ANTIPLATELET |
| MEDCLASS_ANTIPLATELET_P2Y12 | P2Y12 Inhibitor | P2Y12 inhibitors | Clopidogrel, Prasugrel, Ticagrelor | MEDCLASS_ANTIPLATELET |
| MEDCLASS_ANTICOAGULANT | Anticoagulant | Blood thinners | Warfarin, Apixaban, Rivaroxaban | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_ANTICOAGULANT_WARFARIN | Warfarin | Vitamin K antagonist | Warfarin (Coumadin) | MEDCLASS_ANTICOAGULANT |
| MEDCLASS_ANTICOAGULANT_DOAC | DOAC | Direct oral anticoagulants | Apixaban, Rivaroxaban, Dabigatran, Edoxaban | MEDCLASS_ANTICOAGULANT |
| MEDCLASS_ANTICOAGULANT_HEPARIN | Heparin | Heparins | Heparin, Enoxaparin, Dalteparin | MEDCLASS_ANTICOAGULANT |
| MEDCLASS_ANTIARRHYTHMIC | Antiarrhythmic | Rhythm control | Amiodarone, Flecainide, Sotalol | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_ANTIARRHYTHMIC_CLASS_I | Class I Antiarrhythmic | Sodium channel blockers | Flecainide, Propafenone, Lidocaine | MEDCLASS_ANTIARRHYTHMIC |
| MEDCLASS_ANTIARRHYTHMIC_CLASS_III | Class III Antiarrhythmic | Potassium channel blockers | Amiodarone, Sotalol, Dofetilide | MEDCLASS_ANTIARRHYTHMIC |
| MEDCLASS_DIGITALIS | Digitalis | Cardiac glycosides | Digoxin | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_NITRATE | Nitrate | Nitrates | Nitroglycerin, Isosorbide mononitrate | MEDCLASS_CARDIOVASCULAR |
| MEDCLASS_INOTROPE | Inotrope | Positive inotropes | Dobutamine, Milrinone, Dopamine | MEDCLASS_CARDIOVASCULAR |

### Endocrine/Metabolic

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_ENDOCRINE | Endocrine | All endocrine medications | — | — |
| MEDCLASS_ANTIDIABETIC | Antidiabetic | All diabetes medications | — | MEDCLASS_ENDOCRINE |
| MEDCLASS_ANTIDIABETIC_ORAL | Oral Antidiabetic | Oral diabetes meds | — | MEDCLASS_ANTIDIABETIC |
| MEDCLASS_BIGUANIDE | Biguanide | Metformin | Metformin | MEDCLASS_ANTIDIABETIC_ORAL |
| MEDCLASS_SULFONYLUREA | Sulfonylurea | Sulfonylureas | Glipizide, Glyburide, Glimepiride | MEDCLASS_ANTIDIABETIC_ORAL |
| MEDCLASS_DPP4_INHIBITOR | DPP-4 Inhibitor | DPP-4 inhibitors | Sitagliptin, Linagliptin, Saxagliptin | MEDCLASS_ANTIDIABETIC_ORAL |
| MEDCLASS_SGLT2_INHIBITOR | SGLT2 Inhibitor | SGLT2 inhibitors | Empagliflozin, Dapagliflozin, Canagliflozin | MEDCLASS_ANTIDIABETIC_ORAL |
| MEDCLASS_TZD | TZD | Thiazolidinediones | Pioglitazone | MEDCLASS_ANTIDIABETIC_ORAL |
| MEDCLASS_MEGLITINIDE | Meglitinide | Meglitinides | Repaglinide, Nateglinide | MEDCLASS_ANTIDIABETIC_ORAL |
| MEDCLASS_ALPHA_GLUCOSIDASE_INHIBITOR | Alpha-Glucosidase Inhibitor | AGIs | Acarbose, Miglitol | MEDCLASS_ANTIDIABETIC_ORAL |
| MEDCLASS_GLP1_AGONIST | GLP-1 Agonist | GLP-1 receptor agonists | Semaglutide, Liraglutide, Dulaglutide | MEDCLASS_ANTIDIABETIC |
| MEDCLASS_INSULIN | Insulin | All insulins | — | MEDCLASS_ANTIDIABETIC |
| MEDCLASS_INSULIN_RAPID | Rapid-Acting Insulin | Rapid insulins | Lispro, Aspart, Glulisine | MEDCLASS_INSULIN |
| MEDCLASS_INSULIN_SHORT | Short-Acting Insulin | Regular insulin | Regular insulin | MEDCLASS_INSULIN |
| MEDCLASS_INSULIN_INTERMEDIATE | Intermediate-Acting Insulin | NPH | NPH insulin | MEDCLASS_INSULIN |
| MEDCLASS_INSULIN_LONG | Long-Acting Insulin | Basal insulins | Glargine, Detemir, Degludec | MEDCLASS_INSULIN |
| MEDCLASS_INSULIN_MIXED | Mixed Insulin | Pre-mixed insulins | 70/30, 75/25 | MEDCLASS_INSULIN |
| MEDCLASS_THYROID | Thyroid | Thyroid medications | — | MEDCLASS_ENDOCRINE |
| MEDCLASS_THYROID_REPLACEMENT | Thyroid Replacement | T4/T3 replacement | Levothyroxine, Liothyronine | MEDCLASS_THYROID |
| MEDCLASS_ANTITHYROID | Antithyroid | Thyroid suppressants | Methimazole, PTU | MEDCLASS_THYROID |
| MEDCLASS_CORTICOSTEROID | Corticosteroid | All corticosteroids | — | MEDCLASS_ENDOCRINE |
| MEDCLASS_STEROID_SYSTEMIC | Systemic Steroid | Systemic corticosteroids | Prednisone, Methylprednisolone, Dexamethasone | MEDCLASS_CORTICOSTEROID |
| MEDCLASS_STEROID_INHALED | Inhaled Steroid | Inhaled corticosteroids | Fluticasone, Budesonide, Beclomethasone | MEDCLASS_CORTICOSTEROID |
| MEDCLASS_STEROID_TOPICAL | Topical Steroid | Topical corticosteroids | Hydrocortisone, Triamcinolone, Clobetasol | MEDCLASS_CORTICOSTEROID |
| MEDCLASS_STEROID_NASAL | Nasal Steroid | Intranasal corticosteroids | Fluticasone nasal, Mometasone nasal | MEDCLASS_CORTICOSTEROID |
| MEDCLASS_STEROID_OPHTHALMIC | Ophthalmic Steroid | Eye corticosteroids | Prednisolone acetate, Dexamethasone drops | MEDCLASS_CORTICOSTEROID |
| MEDCLASS_BISPHOSPHONATE | Bisphosphonate | Bone resorption inhibitors | Alendronate, Risedronate, Zoledronic acid | MEDCLASS_ENDOCRINE |
| MEDCLASS_HORMONE_REPLACEMENT | Hormone Replacement | HRT | Estrogen, Progesterone, Testosterone | MEDCLASS_ENDOCRINE |
| MEDCLASS_CONTRACEPTIVE | Contraceptive | Hormonal contraceptives | Combined OCP, Progestin-only | MEDCLASS_ENDOCRINE |

### Pain/CNS

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_ANALGESIC | Analgesic | All pain medications | — | — |
| MEDCLASS_NSAID | NSAID | Non-steroidal anti-inflammatory | Ibuprofen, Naproxen, Meloxicam | MEDCLASS_ANALGESIC |
| MEDCLASS_NSAID_NONSELECTIVE | Non-selective NSAID | Non-selective COX inhibitors | Ibuprofen, Naproxen, Indomethacin | MEDCLASS_NSAID |
| MEDCLASS_NSAID_COX2_SELECTIVE | COX-2 Selective NSAID | Selective COX-2 inhibitors | Celecoxib | MEDCLASS_NSAID |
| MEDCLASS_ACETAMINOPHEN | Acetaminophen | Acetaminophen/paracetamol | Acetaminophen (Tylenol) | MEDCLASS_ANALGESIC |
| MEDCLASS_OPIOID | Opioid | Opioid analgesics | — | MEDCLASS_ANALGESIC |
| MEDCLASS_OPIOID_WEAK | Weak Opioid | Codeine, tramadol | Codeine, Tramadol | MEDCLASS_OPIOID |
| MEDCLASS_OPIOID_STRONG | Strong Opioid | Morphine-equivalent | Morphine, Oxycodone, Hydromorphone, Fentanyl | MEDCLASS_OPIOID |
| MEDCLASS_OPIOID_PARTIAL_AGONIST | Partial Opioid Agonist | Buprenorphine | Buprenorphine | MEDCLASS_OPIOID |
| MEDCLASS_OPIOID_ANTAGONIST | Opioid Antagonist | Naloxone, naltrexone | Naloxone, Naltrexone | — |
| MEDCLASS_NEUROPATHIC_PAIN | Neuropathic Pain Agent | Neuropathic pain meds | Gabapentin, Pregabalin, Duloxetine | MEDCLASS_ANALGESIC |
| MEDCLASS_GABAPENTINOID | Gabapentinoid | Gabapentin/pregabalin | Gabapentin, Pregabalin | MEDCLASS_NEUROPATHIC_PAIN |
| MEDCLASS_MUSCLE_RELAXANT | Muscle Relaxant | Skeletal muscle relaxants | Cyclobenzaprine, Baclofen, Tizanidine | — |
| MEDCLASS_LOCAL_ANESTHETIC | Local Anesthetic | Local anesthetics | Lidocaine, Bupivacaine | MEDCLASS_ANALGESIC |
| MEDCLASS_MIGRAINE | Migraine Agent | Migraine treatments | — | — |
| MEDCLASS_TRIPTAN | Triptan | Triptans | Sumatriptan, Rizatriptan, Eletriptan | MEDCLASS_MIGRAINE |
| MEDCLASS_CGRP_INHIBITOR | CGRP Inhibitor | CGRP antagonists | Erenumab, Fremanezumab, Ubrogepant | MEDCLASS_MIGRAINE |

### Psychiatric/Neurologic

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_PSYCH | Psychiatric | All psychiatric meds | — | — |
| MEDCLASS_ANTIDEPRESSANT | Antidepressant | Antidepressants | — | MEDCLASS_PSYCH |
| MEDCLASS_SSRI | SSRI | Selective serotonin reuptake inhibitors | Sertraline, Fluoxetine, Escitalopram, Paroxetine | MEDCLASS_ANTIDEPRESSANT |
| MEDCLASS_SNRI | SNRI | Serotonin-norepinephrine reuptake inhibitors | Venlafaxine, Duloxetine, Desvenlafaxine | MEDCLASS_ANTIDEPRESSANT |
| MEDCLASS_TCA | TCA | Tricyclic antidepressants | Amitriptyline, Nortriptyline, Desipramine | MEDCLASS_ANTIDEPRESSANT |
| MEDCLASS_MAOI | MAOI | MAO inhibitors | Phenelzine, Tranylcypromine, Selegiline | MEDCLASS_ANTIDEPRESSANT |
| MEDCLASS_ANTIDEPRESSANT_ATYPICAL | Atypical Antidepressant | Other antidepressants | Bupropion, Mirtazapine, Trazodone | MEDCLASS_ANTIDEPRESSANT |
| MEDCLASS_ANTIPSYCHOTIC | Antipsychotic | Antipsychotics | — | MEDCLASS_PSYCH |
| MEDCLASS_ANTIPSYCHOTIC_TYPICAL | Typical Antipsychotic | First-generation antipsychotics | Haloperidol, Chlorpromazine, Fluphenazine | MEDCLASS_ANTIPSYCHOTIC |
| MEDCLASS_ANTIPSYCHOTIC_ATYPICAL | Atypical Antipsychotic | Second-generation antipsychotics | Quetiapine, Risperidone, Olanzapine, Aripiprazole | MEDCLASS_ANTIPSYCHOTIC |
| MEDCLASS_ANTIANXIETY | Antianxiety | Anxiolytics | — | MEDCLASS_PSYCH |
| MEDCLASS_BENZODIAZEPINE | Benzodiazepine | Benzodiazepines | Lorazepam, Alprazolam, Clonazepam, Diazepam | MEDCLASS_ANTIANXIETY, MEDCLASS_SEDATIVE |
| MEDCLASS_BENZODIAZEPINE_SHORT | Short-Acting Benzodiazepine | Short-acting benzos | Alprazolam, Triazolam, Midazolam | MEDCLASS_BENZODIAZEPINE |
| MEDCLASS_BENZODIAZEPINE_LONG | Long-Acting Benzodiazepine | Long-acting benzos | Diazepam, Clonazepam, Chlordiazepoxide | MEDCLASS_BENZODIAZEPINE |
| MEDCLASS_BUSPIRONE | Buspirone | Buspirone | Buspirone | MEDCLASS_ANTIANXIETY |
| MEDCLASS_SEDATIVE | Sedative/Hypnotic | Sleep aids | — | MEDCLASS_PSYCH |
| MEDCLASS_NONBENZO_HYPNOTIC | Non-Benzodiazepine Hypnotic | Z-drugs | Zolpidem, Eszopiclone, Zaleplon | MEDCLASS_SEDATIVE |
| MEDCLASS_MELATONIN_AGONIST | Melatonin Agonist | Melatonin-related | Ramelteon, Melatonin | MEDCLASS_SEDATIVE |
| MEDCLASS_OREXIN_ANTAGONIST | Orexin Antagonist | Orexin blockers | Suvorexant, Lemborexant | MEDCLASS_SEDATIVE |
| MEDCLASS_MOOD_STABILIZER | Mood Stabilizer | Mood stabilizers | Lithium, Valproate, Carbamazepine, Lamotrigine | MEDCLASS_PSYCH |
| MEDCLASS_LITHIUM | Lithium | Lithium | Lithium carbonate | MEDCLASS_MOOD_STABILIZER |
| MEDCLASS_STIMULANT | Stimulant | CNS stimulants | Amphetamine, Methylphenidate | MEDCLASS_PSYCH |
| MEDCLASS_ADHD | ADHD Medication | ADHD treatments | Amphetamine, Methylphenidate, Atomoxetine | MEDCLASS_PSYCH |
| MEDCLASS_ANTIEPILEPTIC | Antiepileptic | Antiseizure medications | — | — |
| MEDCLASS_AED_TRADITIONAL | Traditional AED | Older antiepileptics | Phenytoin, Carbamazepine, Valproate, Phenobarbital | MEDCLASS_ANTIEPILEPTIC |
| MEDCLASS_VALPROATE | Valproate | Valproic acid and salts | Sodium valproate, Divalproex | MEDCLASS_AED_TRADITIONAL |
| MEDCLASS_AED_NEWER | Newer AED | Newer antiepileptics | Levetiracetam, Lamotrigine, Topiramate, Lacosamide | MEDCLASS_ANTIEPILEPTIC |
| MEDCLASS_ANTIPARKINSON | Antiparkinsonian | Parkinson's medications | — | — |
| MEDCLASS_DOPAMINE_AGONIST | Dopamine Agonist | DA agonists | Pramipexole, Ropinirole, Rotigotine | MEDCLASS_ANTIPARKINSON |
| MEDCLASS_LEVODOPA | Levodopa | Carbidopa/levodopa | Sinemet, Rytary | MEDCLASS_ANTIPARKINSON |
| MEDCLASS_MAO_B_INHIBITOR | MAO-B Inhibitor | MAO-B inhibitors | Rasagiline, Selegiline | MEDCLASS_ANTIPARKINSON |
| MEDCLASS_COMT_INHIBITOR | COMT Inhibitor | COMT inhibitors | Entacapone | MEDCLASS_ANTIPARKINSON |
| MEDCLASS_DEMENTIA | Dementia Medication | Cognitive enhancers | — | — |
| MEDCLASS_CHOLINESTERASE_INHIBITOR | Cholinesterase Inhibitor | AChE inhibitors | Donepezil, Rivastigmine, Galantamine | MEDCLASS_DEMENTIA |
| MEDCLASS_NMDA_ANTAGONIST | NMDA Antagonist | Memantine | Memantine | MEDCLASS_DEMENTIA |

### Respiratory

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_RESPIRATORY | Respiratory | All respiratory meds | — | — |
| MEDCLASS_BRONCHODILATOR | Bronchodilator | Bronchodilators | — | MEDCLASS_RESPIRATORY |
| MEDCLASS_SABA | SABA | Short-acting beta-agonists | Albuterol, Levalbuterol | MEDCLASS_BRONCHODILATOR |
| MEDCLASS_LABA | LABA | Long-acting beta-agonists | Salmeterol, Formoterol, Vilanterol | MEDCLASS_BRONCHODILATOR |
| MEDCLASS_SAMA | SAMA | Short-acting muscarinic antagonists | Ipratropium | MEDCLASS_BRONCHODILATOR |
| MEDCLASS_LAMA | LAMA | Long-acting muscarinic antagonists | Tiotropium, Umeclidinium | MEDCLASS_BRONCHODILATOR |
| MEDCLASS_ICS | ICS | Inhaled corticosteroids | Fluticasone, Budesonide, Beclomethasone | MEDCLASS_RESPIRATORY, MEDCLASS_STEROID_INHALED |
| MEDCLASS_ICS_LABA | ICS/LABA Combination | ICS/LABA combos | Advair, Symbicort, Breo | MEDCLASS_RESPIRATORY |
| MEDCLASS_TRIPLE_INHALER | Triple Therapy Inhaler | ICS/LAMA/LABA | Trelegy, Breztri | MEDCLASS_RESPIRATORY |
| MEDCLASS_LEUKOTRIENE_MODIFIER | Leukotriene Modifier | Leukotriene antagonists | Montelukast, Zafirlukast | MEDCLASS_RESPIRATORY |
| MEDCLASS_METHYLXANTHINE | Methylxanthine | Theophylline | Theophylline | MEDCLASS_BRONCHODILATOR |
| MEDCLASS_ANTITUSSIVE | Antitussive | Cough suppressants | Dextromethorphan, Benzonatate | MEDCLASS_RESPIRATORY |
| MEDCLASS_EXPECTORANT | Expectorant | Expectorants | Guaifenesin | MEDCLASS_RESPIRATORY |
| MEDCLASS_MUCOLYTIC | Mucolytic | Mucolytics | Acetylcysteine | MEDCLASS_RESPIRATORY |
| MEDCLASS_ANTIHISTAMINE | Antihistamine | Antihistamines | — | — |
| MEDCLASS_ANTIHISTAMINE_H1 | H1 Antihistamine | H1 blockers | — | MEDCLASS_ANTIHISTAMINE |
| MEDCLASS_ANTIHISTAMINE_SEDATING | Sedating Antihistamine | First-generation H1 | Diphenhydramine, Hydroxyzine, Chlorpheniramine | MEDCLASS_ANTIHISTAMINE_H1 |
| MEDCLASS_ANTIHISTAMINE_NONSEDATING | Non-Sedating Antihistamine | Second-generation H1 | Loratadine, Cetirizine, Fexofenadine | MEDCLASS_ANTIHISTAMINE_H1 |
| MEDCLASS_DECONGESTANT | Decongestant | Nasal decongestants | Pseudoephedrine, Phenylephrine, Oxymetazoline | MEDCLASS_RESPIRATORY |
| MEDCLASS_PULMONARY_HYPERTENSION | Pulmonary Hypertension Agent | PAH medications | Sildenafil, Bosentan, Ambrisentan | MEDCLASS_RESPIRATORY |

### Gastrointestinal

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_GI | Gastrointestinal | All GI medications | — | — |
| MEDCLASS_PPI | Proton Pump Inhibitor | PPIs | Omeprazole, Pantoprazole, Esomeprazole | MEDCLASS_GI |
| MEDCLASS_H2_BLOCKER | H2 Blocker | H2 receptor antagonists | Famotidine, Ranitidine | MEDCLASS_GI |
| MEDCLASS_PPI_H2 | PPI/H2 | Acid suppression combined class | Omeprazole, Famotidine | MEDCLASS_GI |
| MEDCLASS_ANTACID | Antacid | Antacids | Calcium carbonate, Aluminum hydroxide, Magnesium hydroxide | MEDCLASS_GI |
| MEDCLASS_ANTIEMETIC | Antiemetic | Antiemetics | — | MEDCLASS_GI |
| MEDCLASS_ANTIEMETIC_5HT3 | 5-HT3 Antagonist | Serotonin antagonists | Ondansetron, Granisetron | MEDCLASS_ANTIEMETIC |
| MEDCLASS_ANTIEMETIC_DOPA | Dopamine Antagonist Antiemetic | DA antagonists | Metoclopramide, Prochlorperazine | MEDCLASS_ANTIEMETIC |
| MEDCLASS_ANTIEMETIC_NK1 | NK1 Antagonist | NK1 antagonists | Aprepitant, Fosaprepitant | MEDCLASS_ANTIEMETIC |
| MEDCLASS_PROKINETIC | Prokinetic | GI motility agents | Metoclopramide, Erythromycin | MEDCLASS_GI |
| MEDCLASS_LAXATIVE | Laxative | Laxatives | — | MEDCLASS_GI |
| MEDCLASS_LAXATIVE_OSMOTIC | Osmotic Laxative | Osmotic agents | Polyethylene glycol, Lactulose, Magnesium citrate | MEDCLASS_LAXATIVE |
| MEDCLASS_LAXATIVE_STIMULANT | Stimulant Laxative | Stimulant laxatives | Bisacodyl, Senna | MEDCLASS_LAXATIVE |
| MEDCLASS_LAXATIVE_STOOL_SOFTENER | Stool Softener | Stool softeners | Docusate | MEDCLASS_LAXATIVE |
| MEDCLASS_LAXATIVE_BULK | Bulk Laxative | Fiber laxatives | Psyllium, Methylcellulose | MEDCLASS_LAXATIVE |
| MEDCLASS_ANTIDIARRHEAL | Antidiarrheal | Antidiarrheals | Loperamide, Diphenoxylate | MEDCLASS_GI |
| MEDCLASS_ANTISPASMODIC | Antispasmodic | GI antispasmodics | Dicyclomine, Hyoscyamine | MEDCLASS_GI |
| MEDCLASS_IBD_AGENT | IBD Agent | IBD medications | Mesalamine, Sulfasalazine, Budesonide | MEDCLASS_GI |
| MEDCLASS_URSODIOL | Ursodiol | Ursodeoxycholic acid | Ursodiol | MEDCLASS_GI |
| MEDCLASS_PANCREATIC_ENZYME | Pancreatic Enzyme | Pancrelipase | Pancrelipase (Creon) | MEDCLASS_GI |

### Immunologic/Rheumatologic

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_IMMUNOLOGIC | Immunologic | All immunologic meds | — | — |
| MEDCLASS_IMMUNOSUPPRESSANT | Immunosuppressant | Immunosuppressants | — | MEDCLASS_IMMUNOLOGIC |
| MEDCLASS_CALCINEURIN_INHIBITOR | Calcineurin Inhibitor | CNIs | Tacrolimus, Cyclosporine | MEDCLASS_IMMUNOSUPPRESSANT |
| MEDCLASS_ANTIMETABOLITE | Antimetabolite | Antimetabolites | Mycophenolate, Azathioprine | MEDCLASS_IMMUNOSUPPRESSANT |
| MEDCLASS_THIOPURINE | Thiopurine | Thiopurines | Azathioprine, Mercaptopurine | MEDCLASS_ANTIMETABOLITE |
| MEDCLASS_MTOR_INHIBITOR | mTOR Inhibitor | mTOR inhibitors | Sirolimus, Everolimus | MEDCLASS_IMMUNOSUPPRESSANT |
| MEDCLASS_DMARD | DMARD | Disease-modifying antirheumatic drugs | — | MEDCLASS_IMMUNOLOGIC |
| MEDCLASS_DMARD_CONVENTIONAL | Conventional DMARD | Traditional DMARDs | Methotrexate, Sulfasalazine, Hydroxychloroquine, Leflunomide | MEDCLASS_DMARD |
| MEDCLASS_METHOTREXATE | Methotrexate | Methotrexate, any dose | Methotrexate | MEDCLASS_DMARD_CONVENTIONAL, MEDCLASS_ANTIMETABOLITE |
| MEDCLASS_DMARD_BIOLOGIC | Biologic DMARD | Biologic DMARDs | — | MEDCLASS_DMARD |
| MEDCLASS_TNF_INHIBITOR | TNF Inhibitor | TNF-alpha inhibitors | Adalimumab, Etanercept, Infliximab | MEDCLASS_DMARD_BIOLOGIC |
| MEDCLASS_IL_INHIBITOR | IL Inhibitor | Interleukin inhibitors | Tocilizumab, Ustekinumab, Secukinumab | MEDCLASS_DMARD_BIOLOGIC |
| MEDCLASS_JAK_INHIBITOR | JAK Inhibitor | JAK inhibitors | Tofacitinib, Baricitinib, Upadacitinib | MEDCLASS_DMARD |
| MEDCLASS_COLCHICINE | Colchicine | Colchicine | Colchicine | MEDCLASS_IMMUNOLOGIC |
| MEDCLASS_URICOSURIC | Uricosuric | Uric acid lowering | Allopurinol, Febuxostat, Probenecid | MEDCLASS_IMMUNOLOGIC |

### Oncologic

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_ONCOLOGIC | Oncologic | All cancer medications | — | — |
| MEDCLASS_CHEMOTHERAPY | Chemotherapy | Cytotoxic chemotherapy | — | MEDCLASS_ONCOLOGIC |
| MEDCLASS_CHEMO_ALKYLATING | Alkylating Agent | Alkylating agents | Cyclophosphamide, Cisplatin, Carboplatin | MEDCLASS_CHEMOTHERAPY |
| MEDCLASS_CHEMO_ANTIMETABOLITE | Antimetabolite Chemo | Antimetabolites | 5-FU, Methotrexate, Gemcitabine | MEDCLASS_CHEMOTHERAPY |
| MEDCLASS_CHEMO_TAXANE | Taxane | Taxanes | Paclitaxel, Docetaxel | MEDCLASS_CHEMOTHERAPY |
| MEDCLASS_CHEMO_ANTHRACYCLINE | Anthracycline | Anthracyclines | Doxorubicin, Epirubicin | MEDCLASS_CHEMOTHERAPY |
| MEDCLASS_TARGETED_THERAPY | Targeted Therapy | Targeted cancer therapies | — | MEDCLASS_ONCOLOGIC |
| MEDCLASS_TYROSINE_KINASE_INHIBITOR | Tyrosine Kinase Inhibitor | TKIs | Imatinib, Erlotinib, Osimertinib | MEDCLASS_TARGETED_THERAPY |
| MEDCLASS_HORMONE_THERAPY_CANCER | Hormonal Cancer Therapy | Endocrine cancer therapy | Tamoxifen, Letrozole, Enzalutamide | MEDCLASS_ONCOLOGIC |
| MEDCLASS_IMMUNOTHERAPY | Immunotherapy | Cancer immunotherapy | — | MEDCLASS_ONCOLOGIC |
| MEDCLASS_CHECKPOINT_INHIBITOR | Checkpoint Inhibitor | PD-1/PD-L1/CTLA-4 inhibitors | Pembrolizumab, Nivolumab, Ipilimumab | MEDCLASS_IMMUNOTHERAPY |
| MEDCLASS_SUPPORTIVE_ONCOLOGY | Supportive Oncology | Cancer supportive care | Filgrastim, Darbepoetin, Palonosetron | MEDCLASS_ONCOLOGIC |

### Urologic

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_UROLOGIC | Urologic | All urologic meds | — | — |
| MEDCLASS_ALPHA_BLOCKER_BPH | Alpha Blocker (BPH) | Alpha blockers for BPH | Tamsulosin, Alfuzosin, Silodosin | MEDCLASS_UROLOGIC |
| MEDCLASS_5ARI | 5-Alpha Reductase Inhibitor | 5-ARIs | Finasteride, Dutasteride | MEDCLASS_UROLOGIC |
| MEDCLASS_ANTICHOLINERGIC_BLADDER | Anticholinergic (Bladder) | Bladder antimuscarinics | Oxybutynin, Tolterodine, Solifenacin | MEDCLASS_UROLOGIC |
| MEDCLASS_BETA3_AGONIST | Beta-3 Agonist | Beta-3 agonists | Mirabegron, Vibegron | MEDCLASS_UROLOGIC |
| MEDCLASS_PDE5_INHIBITOR | PDE5 Inhibitor | PDE5 inhibitors | Sildenafil, Tadalafil, Vardenafil | MEDCLASS_UROLOGIC |
| MEDCLASS_POTASSIUM_BINDER | Potassium Binder | K+ binders | Patiromer, Sodium zirconium cyclosilicate | — |
| MEDCLASS_PHOSPHATE_BINDER | Phosphate Binder | Phosphate binders | Sevelamer, Calcium acetate, Lanthanum | — |

### Other

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| MEDCLASS_SUPPLEMENT | Supplement | Vitamins, minerals, supplements | — | — |
| MEDCLASS_VITAMIN | Vitamin | Vitamins | Vitamin D, Vitamin B12, Folic acid, Vitamin C | MEDCLASS_SUPPLEMENT |
| MEDCLASS_MINERAL | Mineral | Minerals | Calcium, Iron, Magnesium, Zinc | MEDCLASS_SUPPLEMENT |
| MEDCLASS_HERBAL | Herbal | Herbal supplements | Fish oil, Probiotics | MEDCLASS_SUPPLEMENT |
| MEDCLASS_VACCINE | Vaccine | Vaccines | Influenza, COVID-19, Pneumococcal, Shingrix | — |
| MEDCLASS_VACCINE_LIVE | Live Vaccine | Live attenuated vaccines | - | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_BCG | BCG Vaccine | Tuberculosis vaccine | BCG | MEDCLASS_VACCINE_LIVE |
| MEDCLASS_VACCINE_MMR | MMR Vaccine | Measles, mumps, rubella, alone or combined | MMR, MR, Measles | MEDCLASS_VACCINE_LIVE |
| MEDCLASS_VACCINE_VARICELLA | Varicella Vaccine | Chickenpox vaccine | Varivax | MEDCLASS_VACCINE_LIVE |
| MEDCLASS_VACCINE_YELLOW_FEVER | Yellow Fever Vaccine | Yellow fever vaccine | YF-Vax, Stamaril | MEDCLASS_VACCINE_LIVE |
| MEDCLASS_VACCINE_ROTAVIRUS | Rotavirus Vaccine | Rotavirus vaccine | Rotarix, RotaTeq, Rotavac | MEDCLASS_VACCINE_LIVE |
| MEDCLASS_VACCINE_POLIO | Polio Vaccine | Polio vaccine, oral (live) or inactivated | OPV, IPV | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_DTP | DTP Vaccine | Diphtheria, tetanus, pertussis combinations | Pentavalent, DTaP, Tdap | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_TETANUS | Tetanus Vaccine | Tetanus toxoid, alone or with diphtheria | TT, Td | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_HIB | Hib Vaccine | Haemophilus influenzae type b | Hib | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_HEPATITIS_A | Hepatitis A Vaccine | Hepatitis A vaccine | Havrix | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_HEPATITIS_B | Hepatitis B Vaccine | Hepatitis B vaccine | Engerix-B | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_PNEUMOCOCCAL | Pneumococcal Vaccine | Pneumococcal vaccine | PCV13, PPSV23 | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_MENINGOCOCCAL | Meningococcal Vaccine | Meningococcal vaccine | MenACWY, MenB | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_HPV | HPV Vaccine | Human papillomavirus vaccine | Gardasil, Cervarix | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_INFLUENZA | Influenza Vaccine | Seasonal flu vaccine | Fluzone | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_COVID19 | COVID-19 Vaccine | COVID-19 vaccine | Comirnaty, Covishield | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_TYPHOID | Typhoid Vaccine | Typhoid vaccine | Typbar-TCV | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_RABIES | Rabies Vaccine | Rabies vaccine | Rabipur | MEDCLASS_VACCINE |
| MEDCLASS_VACCINE_ZOSTER | Shingles Vaccine | Herpes zoster vaccine | Shingrix | MEDCLASS_VACCINE |
| MEDCLASS_ELECTROLYTE | Electrolyte Replacement | Electrolytes | Potassium chloride, Magnesium oxide, Sodium chloride | — |
| MEDCLASS_ORAL_REHYDRATION | Oral Rehydration | Oral rehydration salts | ORS | MEDCLASS_ELECTROLYTE |
| MEDCLASS_POTASSIUM_SUPPLEMENT | Potassium Supplement | Potassium salts | Potassium chloride | MEDCLASS_ELECTROLYTE |
| MEDCLASS_IRON | Iron | Iron preparations | Ferrous sulfate, Iron sucrose | MEDCLASS_MINERAL |
| MEDCLASS_EPINEPHRINE | Epinephrine | Epinephrine | EpiPen, Epinephrine auto-injector | — |
| MEDCLASS_ANTIVENOM | Antivenom | Antivenoms | Snake antivenom, Scorpion antivenom | - |
| MEDCLASS_IMMUNOGLOBULIN | Immunoglobulin | Immunoglobulins | IVIG, Rabies immunoglobulin, Anti-D | - |
| MEDCLASS_ANTIDOTE | Antidote | Antidotes and chelators | Acetylcysteine, Atropine, Pralidoxime, Deferasirox | - |
| MEDCLASS_OXYTOCIC | Oxytocic | Uterotonics | Oxytocin, Misoprostol, Ergometrine | - |
| MEDCLASS_TOCOLYTIC | Tocolytic | Medicines that delay labor | Nifedipine, Atosiban | - |
| MEDCLASS_RETINOID_SYSTEMIC | Systemic Retinoid | Oral retinoids | Isotretinoin, Acitretin | - |
| MEDCLASS_ANTISEPTIC | Antiseptic | Skin and wound antiseptics | Chlorhexidine, Povidone-iodine | - |
| MEDCLASS_OPHTHALMIC | Ophthalmic | Eye medications | — | — |
| MEDCLASS_OPHTHALMIC_GLAUCOMA | Glaucoma Agent | Glaucoma medications | Latanoprost, Timolol, Brimonidine | MEDCLASS_OPHTHALMIC |
| MEDCLASS_OPHTHALMIC_ANTIBIOTIC | Ophthalmic Antibiotic | Eye antibiotics | Erythromycin ophthalmic, Ciprofloxacin drops | MEDCLASS_OPHTHALMIC |
| MEDCLASS_OTIC | Otic | Ear medications | Ofloxacin otic, Ciprodex | — |
| MEDCLASS_TOPICAL_ANTIFUNGAL | Topical Antifungal | Topical antifungals | Clotrimazole, Terbinafine, Ketoconazole | — |
| MEDCLASS_TOPICAL_ANTIBIOTIC | Topical Antibiotic | Topical antibiotics | Mupirocin, Bacitracin, Neosporin | — |
| MEDCLASS_CONTRAST | Contrast Agent | Iodinated and gadolinium imaging contrast | Iohexol, Iopamidol, Gadobutrol | — |
| MEDCLASS_OTHER | Other Medication | Unclassified medication | — | — |

---

## Axis 7: CONDITION CLUSTERS (COND_*)

| Tag ID | Display Name | Definition | ICD-10 Range | Parent Tags |
|--------|--------------|------------|--------------|-------------|
| **Cardiovascular** |
| COND_HYPERTENSION | Hypertension | High blood pressure | I10-I16 | ORGAN_CARDIAC |
| COND_HYPERTENSION_ESSENTIAL | Essential Hypertension | Primary hypertension | I10 | COND_HYPERTENSION |
| COND_HYPERTENSION_SECONDARY | Secondary Hypertension | Secondary hypertension | I15 | COND_HYPERTENSION |
| COND_HYPERTENSION_RESISTANT | Resistant Hypertension | Treatment-resistant HTN | — | COND_HYPERTENSION |
| COND_HYPOTENSION | Hypotension | Low blood pressure | I95 | ORGAN_CARDIAC |
| COND_CAD | Coronary Artery Disease | Coronary atherosclerosis | I25 | ORGAN_CARDIAC |
| COND_MI | Myocardial Infarction | Heart attack | I21-I22 | COND_CAD |
| COND_MI_STEMI | STEMI | ST-elevation MI | I21.0-I21.3 | COND_MI |
| COND_MI_NSTEMI | NSTEMI | Non-ST-elevation MI | I21.4 | COND_MI |
| COND_ANGINA | Angina | Chest pain from heart | I20 | COND_CAD |
| COND_HEART_FAILURE | Heart Failure | Congestive heart failure | I50 | ORGAN_CARDIAC |
| COND_HF_PRESERVED | HFpEF | Heart failure with preserved EF | I50.30-32 | COND_HEART_FAILURE |
| COND_HF_REDUCED | HFrEF | Heart failure with reduced EF | I50.20-23 | COND_HEART_FAILURE |
| COND_HF_MIDRANGE | HFmrEF | Heart failure with mid-range EF | — | COND_HEART_FAILURE |
| COND_ARRHYTHMIA | Arrhythmia | Cardiac rhythm disorders | I47-I49 | ORGAN_CARDIAC |
| COND_AFIB | Atrial Fibrillation | AFib | I48.0-I48.2 | COND_ARRHYTHMIA |
| COND_AFLUTTER | Atrial Flutter | AFlutter | I48.3-I48.4 | COND_ARRHYTHMIA |
| COND_SVT | Supraventricular Tachycardia | SVT | I47.1 | COND_ARRHYTHMIA |
| COND_VT | Ventricular Tachycardia | VTach | I47.2 | COND_ARRHYTHMIA |
| COND_VF | Ventricular Fibrillation | VFib | I49.01 | COND_ARRHYTHMIA |
| COND_BRADYCARDIA | Bradycardia | Slow heart rate | R00.1, I49.5 | COND_ARRHYTHMIA |
| COND_HEART_BLOCK | Heart Block | AV block | I44 | COND_ARRHYTHMIA |
| COND_QT_PROLONGATION | QT Prolongation | Long QT, congenital or acquired | I45.81 | COND_ARRHYTHMIA |
| COND_VALVULAR | Valvular Heart Disease | Valve disorders | I34-I39 | ORGAN_CARDIAC |
| COND_RHEUMATIC_HEART_DISEASE | Rheumatic Heart Disease | Chronic valve damage after rheumatic fever | I05-I09 | COND_VALVULAR |
| COND_AORTIC_STENOSIS | Aortic Stenosis | AS | I35.0 | COND_VALVULAR |
| COND_AORTIC_REGURG | Aortic Regurgitation | AR | I35.1 | COND_VALVULAR |
| COND_MITRAL_STENOSIS | Mitral Stenosis | MS | I34.2 | COND_VALVULAR |
| COND_MITRAL_REGURG | Mitral Regurgitation | MR | I34.0 | COND_VALVULAR |
| COND_CARDIOMYOPATHY | Cardiomyopathy | Heart muscle disease | I42 | ORGAN_CARDIAC |
| COND_PERICARDITIS | Pericarditis | Pericardial inflammation | I30-I32 | ORGAN_CARDIAC |
| COND_STROKE_TIA | Stroke/TIA | Cerebrovascular event | I63-I66, G45 | ORGAN_NEURO, ORGAN_VASCULAR |
| COND_STROKE_ISCHEMIC | Ischemic Stroke | Ischemic stroke | I63 | COND_STROKE_TIA |
| COND_STROKE_HEMORRHAGIC | Hemorrhagic Stroke | Hemorrhagic stroke | I60-I62 | COND_STROKE_TIA |
| COND_TIA | TIA | Transient ischemic attack | G45 | COND_STROKE_TIA |
| COND_DYSLIPIDEMIA | Dyslipidemia | Abnormal lipids | E78 | ORGAN_CARDIAC |
| COND_HYPERLIPIDEMIA | Hyperlipidemia | High cholesterol/triglycerides | E78.0-E78.5 | COND_DYSLIPIDEMIA |
| COND_PAD | Peripheral Arterial Disease | PAD | I70.2 | ORGAN_VASCULAR |
| COND_DVT | Deep Vein Thrombosis | DVT | I82 | ORGAN_VASCULAR |
| COND_PE | Pulmonary Embolism | PE | I26 | ORGAN_VASCULAR, ORGAN_RESPIRATORY |
| COND_VTE | Venous Thromboembolism | DVT/PE | I26, I82 | ORGAN_VASCULAR |
| COND_AAA | Abdominal Aortic Aneurysm | AAA | I71.4 | ORGAN_VASCULAR |
| **Endocrine/Metabolic** |
| COND_DIABETES | Diabetes Mellitus | Diabetes | E08-E13 | ORGAN_ENDOCRINE |
| COND_DIABETES_TYPE1 | Type 1 Diabetes | T1DM | E10 | COND_DIABETES |
| COND_DIABETES_TYPE2 | Type 2 Diabetes | T2DM | E11 | COND_DIABETES |
| COND_DIABETES_GESTATIONAL | Gestational Diabetes | GDM | O24.4 | COND_DIABETES, COND_PREGNANCY |
| COND_PREDIABETES | Prediabetes | Impaired glucose tolerance | R73.0 | COND_DIABETES |
| COND_DM_NEUROPATHY | Diabetic Neuropathy | DM neuropathy | E11.4 | COND_DIABETES, ORGAN_NEURO |
| COND_DM_NEPHROPATHY | Diabetic Nephropathy | DM kidney disease | E11.2 | COND_DIABETES, ORGAN_RENAL |
| COND_DM_RETINOPATHY | Diabetic Retinopathy | DM eye disease | E11.3 | COND_DIABETES, ORGAN_OPHTHALMIC |
| COND_THYROID_DISEASE | Thyroid Disease | Thyroid disorders | E00-E07 | ORGAN_ENDOCRINE |
| COND_HYPOTHYROIDISM | Hypothyroidism | Underactive thyroid | E03 | COND_THYROID_DISEASE |
| COND_HYPERTHYROIDISM | Hyperthyroidism | Overactive thyroid | E05 | COND_THYROID_DISEASE |
| COND_THYROID_NODULE | Thyroid Nodule | Thyroid nodule | E04 | COND_THYROID_DISEASE |
| COND_GOITER | Goiter | Enlarged thyroid, incl. iodine deficiency | E01, E04 | COND_THYROID_DISEASE |
| COND_OBESITY | Obesity | Obesity | E66 | ORGAN_ENDOCRINE, ORGAN_NUTRITIONAL |
| COND_OVERWEIGHT | Overweight | Overweight | E66.3 | ORGAN_NUTRITIONAL |
| COND_METABOLIC_SYNDROME | Metabolic Syndrome | Metabolic syndrome | E88.81 | ORGAN_ENDOCRINE |
| COND_ADRENAL_DISORDER | Adrenal Disorder | Adrenal gland disorders | E27 | ORGAN_ENDOCRINE |
| COND_PITUITARY_DISORDER | Pituitary Disorder | Pituitary disorders | E22-E23 | ORGAN_ENDOCRINE |
| COND_VITAMIN_D_DEFICIENCY | Vitamin D Deficiency | Low vitamin D | E55 | ORGAN_NUTRITIONAL |
| COND_VITAMIN_A_DEFICIENCY | Vitamin A Deficiency | Vitamin A deficiency, night blindness | E50 | ORGAN_NUTRITIONAL, ORGAN_OPHTHALMIC |
| COND_DKA | Diabetic Ketoacidosis | DKA | E10.1, E11.1 | COND_DIABETES |
| COND_HYPOGLYCEMIA | Hypoglycemia | Low blood glucose | E16.0-E16.2 | ORGAN_ENDOCRINE |
| COND_ELECTROLYTE_DISORDER | Electrolyte Disorder | Abnormal electrolytes | E87, E83 | ORGAN_RENAL |
| COND_HYPERKALEMIA | Hyperkalemia | High potassium | E87.5 | COND_ELECTROLYTE_DISORDER |
| COND_HYPOKALEMIA | Hypokalemia | Low potassium | E87.6 | COND_ELECTROLYTE_DISORDER |
| COND_HYPERNATREMIA | Hypernatremia | High sodium | E87.0 | COND_ELECTROLYTE_DISORDER |
| COND_HYPONATREMIA | Hyponatremia | Low sodium | E87.1 | COND_ELECTROLYTE_DISORDER |
| COND_HYPERCALCEMIA | Hypercalcemia | High calcium | E83.52 | COND_ELECTROLYTE_DISORDER |
| COND_HYPOCALCEMIA | Hypocalcemia | Low calcium | E83.51 | COND_ELECTROLYTE_DISORDER |
| **Respiratory** |
| COND_ASTHMA | Asthma | Asthma | J45 | ORGAN_RESPIRATORY |
| COND_ASTHMA_INTERMITTENT | Intermittent Asthma | Mild intermittent asthma | J45.20 | COND_ASTHMA |
| COND_ASTHMA_PERSISTENT | Persistent Asthma | Persistent asthma | J45.30-J45.50 | COND_ASTHMA |
| COND_COPD | COPD | Chronic obstructive pulmonary disease | J44 | ORGAN_RESPIRATORY |
| COND_COPD_EMPHYSEMA | Emphysema | Emphysema | J43 | COND_COPD |
| COND_COPD_BRONCHITIS | Chronic Bronchitis | Chronic bronchitis | J42 | COND_COPD |
| COND_COPD_EXACERBATION | COPD Exacerbation | AECOPD | J44.1 | COND_COPD |
| COND_PNEUMONIA | Pneumonia | Lung infection | J12-J18 | ORGAN_RESPIRATORY, ORGAN_INFECTIOUS |
| COND_PNEUMONIA_CAP | Community-Acquired Pneumonia | CAP | J18.9 | COND_PNEUMONIA |
| COND_PNEUMONIA_HAP | Hospital-Acquired Pneumonia | HAP/VAP | J18.9 | COND_PNEUMONIA |
| COND_PNEUMONIA_ASPIRATION | Aspiration Pneumonia | Aspiration pneumonitis | J69 | COND_PNEUMONIA |
| COND_BRONCHITIS_ACUTE | Acute Bronchitis | Acute bronchitis | J20 | ORGAN_RESPIRATORY |
| COND_OSA | Obstructive Sleep Apnea | OSA | G47.33 | ORGAN_RESPIRATORY |
| COND_PULMONARY_FIBROSIS | Pulmonary Fibrosis | ILD/IPF | J84 | ORGAN_RESPIRATORY |
| COND_PULMONARY_HYPERTENSION | Pulmonary Hypertension | PAH | I27 | ORGAN_RESPIRATORY, ORGAN_CARDIAC |
| COND_RESPIRATORY_FAILURE | Respiratory Failure | Respiratory failure | J96 | ORGAN_RESPIRATORY |
| COND_PLEURAL_EFFUSION | Pleural Effusion | Pleural effusion | J90-J91 | ORGAN_RESPIRATORY |
| COND_ALLERGIC_RHINITIS | Allergic Rhinitis | Hay fever | J30 | ORGAN_ENT, ORGAN_ALLERGY |
| COND_SINUSITIS | Sinusitis | Sinus infection | J32 | ORGAN_ENT |
| **Renal** |
| COND_CKD | Chronic Kidney Disease | CKD | N18 | ORGAN_RENAL |
| COND_CKD_STAGE1 | CKD Stage 1 | CKD G1 | N18.1 | COND_CKD |
| COND_CKD_STAGE2 | CKD Stage 2 | CKD G2 | N18.2 | COND_CKD |
| COND_CKD_STAGE3 | CKD Stage 3 | CKD G3 | N18.3 | COND_CKD |
| COND_CKD_STAGE4 | CKD Stage 4 | CKD G4 | N18.4 | COND_CKD |
| COND_CKD_STAGE5 | CKD Stage 5 | CKD G5 | N18.5 | COND_CKD |
| COND_ESRD | End-Stage Renal Disease | ESRD | N18.6 | COND_CKD |
| COND_AKI | Acute Kidney Injury | AKI | N17 | ORGAN_RENAL |
| COND_NEPHROLITHIASIS | Nephrolithiasis | Kidney stones | N20 | ORGAN_RENAL |
| COND_NEPHROTIC_SYNDROME | Nephrotic Syndrome | Nephrotic syndrome | N04 | ORGAN_RENAL |
| COND_GLOMERULONEPHRITIS | Glomerulonephritis | GN | N00-N08 | ORGAN_RENAL |
| **GI/Hepatic** |
| COND_GERD | GERD | Gastroesophageal reflux | K21 | ORGAN_GI |
| COND_PUD | Peptic Ulcer Disease | Stomach/duodenal ulcer | K25-K27 | ORGAN_GI |
| COND_GASTRITIS | Gastritis | Stomach inflammation | K29 | ORGAN_GI |
| COND_GI_BLEED | GI Bleeding | GI hemorrhage | K92.0-K92.2 | ORGAN_GI |
| COND_IBD | Inflammatory Bowel Disease | IBD | K50-K51 | ORGAN_GI |
| COND_CROHNS | Crohn's Disease | Crohn's | K50 | COND_IBD |
| COND_UC | Ulcerative Colitis | UC | K51 | COND_IBD |
| COND_IBS | Irritable Bowel Syndrome | IBS | K58 | ORGAN_GI |
| COND_DIVERTICULOSIS | Diverticulosis | Diverticular disease | K57 | ORGAN_GI |
| COND_DIVERTICULITIS | Diverticulitis | Diverticulitis | K57.2 | COND_DIVERTICULOSIS |
| COND_CONSTIPATION | Constipation | Constipation | K59.0 | ORGAN_GI |
| COND_DIARRHEA | Diarrhea | Diarrhea | K59.1, R19.7 | ORGAN_GI |
| COND_CELIAC | Celiac Disease | Celiac disease | K90.0 | ORGAN_GI |
| COND_PANCREATITIS | Pancreatitis | Pancreatitis | K85-K86 | ORGAN_PANCREATIC |
| COND_PANCREATITIS_ACUTE | Acute Pancreatitis | Acute pancreatitis | K85 | COND_PANCREATITIS |
| COND_PANCREATITIS_CHRONIC | Chronic Pancreatitis | Chronic pancreatitis | K86 | COND_PANCREATITIS |
| COND_LIVER_DISEASE | Liver Disease | Hepatic disorders | K70-K77 | ORGAN_HEPATIC |
| COND_CIRRHOSIS | Cirrhosis | Liver cirrhosis | K74 | COND_LIVER_DISEASE |
| COND_HEPATITIS | Hepatitis | Hepatitis | B15-B19, K70-K75 | COND_LIVER_DISEASE |
| COND_HEPATITIS_B | Hepatitis B | HBV | B16-B18 | COND_HEPATITIS |
| COND_HEPATITIS_A | Hepatitis A | HAV | B15 | COND_HEPATITIS, ORGAN_INFECTIOUS |
| COND_HEPATITIS_E | Hepatitis E | HEV | B17.2 | COND_HEPATITIS, ORGAN_INFECTIOUS |
| COND_HEPATITIS_C | Hepatitis C | HCV | B17.1, B18.2 | COND_HEPATITIS |
| COND_NAFLD | NAFLD | Non-alcoholic fatty liver | K76.0 | COND_LIVER_DISEASE |
| COND_NASH | NASH | Non-alcoholic steatohepatitis | K75.81 | COND_NAFLD |
| COND_GALLSTONES | Gallstones | Cholelithiasis | K80 | ORGAN_HEPATIC |
| COND_CHOLECYSTITIS | Cholecystitis | Gallbladder inflammation | K81 | ORGAN_HEPATIC |
| COND_APPENDICITIS | Appendicitis | Appendicitis | K35-K37 | ORGAN_GI |
| COND_HERNIA | Hernia | Inguinal, umbilical, incisional, hiatal hernia | K40-K46 | ORGAN_GI |
| COND_HEMORRHOIDS | Hemorrhoids | Piles | K64 | ORGAN_GI |
| COND_ANAL_FISSURE | Anal Fissure or Fistula | Anal fissure, anorectal fistula | K60 | ORGAN_GI |
| COND_BOWEL_OBSTRUCTION | Bowel Obstruction | Intestinal obstruction, ileus | K56 | ORGAN_GI |
| **Hematologic** |
| COND_ANEMIA | Anemia | Anemia | D50-D64 | ORGAN_HEME |
| COND_ANEMIA_IRON_DEFICIENCY | Iron Deficiency Anemia | IDA | D50 | COND_ANEMIA |
| COND_ANEMIA_B12_FOLATE | B12/Folate Deficiency | B12/folate deficiency | D51-D52 | COND_ANEMIA |
| COND_ANEMIA_CHRONIC_DISEASE | Anemia of Chronic Disease | ACD | D63 | COND_ANEMIA |
| COND_ANEMIA_HEMOLYTIC | Hemolytic Anemia | Hemolytic anemia | D55-D59 | COND_ANEMIA |
| COND_ANEMIA_APLASTIC | Aplastic Anemia | Aplastic anemia | D61 | COND_ANEMIA |
| COND_BLEEDING_DISORDER | Bleeding Disorder | Coagulopathy | D65-D68 | ORGAN_HEME |
| COND_HEMOPHILIA | Hemophilia | Hemophilia A, B and von Willebrand disease | D66-D68.0 | COND_BLEEDING_DISORDER |
| COND_SICKLE_CELL | Sickle Cell Disease | Sickle cell disease | D57 | COND_ANEMIA_HEMOLYTIC |
| COND_THALASSEMIA | Thalassemia | Alpha or beta thalassemia | D56 | COND_ANEMIA_HEMOLYTIC |
| COND_G6PD_DEFICIENCY | G6PD Deficiency | Glucose-6-phosphate dehydrogenase deficiency | D55.0 | COND_ANEMIA_HEMOLYTIC |
| COND_THROMBOCYTOPENIA | Thrombocytopenia | Low platelets | D69.6 | ORGAN_HEME |
| COND_LEUKOCYTOSIS | Leukocytosis | High WBC | D72.8 | ORGAN_HEME |
| COND_NEUTROPENIA | Neutropenia | Low neutrophils | D70 | ORGAN_HEME |
| **Oncologic** |
| COND_CANCER | Cancer | Malignancy | C00-C97 | ORGAN_ONCOLOGIC |
| COND_CANCER_BREAST | Breast Cancer | Breast malignancy | C50 | COND_CANCER |
| COND_CANCER_LUNG | Lung Cancer | Lung malignancy | C34 | COND_CANCER |
| COND_CANCER_COLON | Colon Cancer | Colorectal cancer | C18-C20 | COND_CANCER |
| COND_CANCER_PROSTATE | Prostate Cancer | Prostate malignancy | C61 | COND_CANCER |
| COND_CANCER_SKIN | Skin Cancer | Skin malignancy | C43-C44 | COND_CANCER |
| COND_MELANOMA | Melanoma | Melanoma | C43 | COND_CANCER_SKIN |
| COND_CANCER_BLADDER | Bladder Cancer | Bladder malignancy | C67 | COND_CANCER |
| COND_CANCER_KIDNEY | Kidney Cancer | Renal cell carcinoma | C64 | COND_CANCER |
| COND_CANCER_PANCREATIC | Pancreatic Cancer | Pancreatic malignancy | C25 | COND_CANCER |
| COND_CANCER_LIVER | Liver Cancer | HCC | C22 | COND_CANCER |
| COND_CANCER_OVARIAN | Ovarian Cancer | Ovarian malignancy | C56 | COND_CANCER |
| COND_CANCER_UTERINE | Uterine Cancer | Endometrial cancer | C54-C55 | COND_CANCER |
| COND_CANCER_CERVICAL | Cervical Cancer | Cervical malignancy | C53 | COND_CANCER |
| COND_CANCER_THYROID | Thyroid Cancer | Thyroid malignancy | C73 | COND_CANCER |
| COND_CANCER_HEAD_NECK | Head and Neck Cancer | H&N malignancy | C00-C14, C30-C32 | COND_CANCER |
| COND_CANCER_ESOPHAGEAL | Esophageal Cancer | Esophageal malignancy | C15 | COND_CANCER |
| COND_CANCER_GASTRIC | Gastric Cancer | Stomach cancer | C16 | COND_CANCER |
| COND_LEUKEMIA | Leukemia | Leukemia | C91-C95 | COND_CANCER, ORGAN_HEME |
| COND_LYMPHOMA | Lymphoma | Lymphoma | C81-C86 | COND_CANCER, ORGAN_HEME |
| COND_MULTIPLE_MYELOMA | Multiple Myeloma | Myeloma | C90 | COND_CANCER, ORGAN_HEME |
| COND_CANCER_METASTATIC | Metastatic Cancer | Metastatic disease | C77-C79 | COND_CANCER |
| **Neurological** |
| COND_MIGRAINE | Migraine | Migraine headache | G43 | ORGAN_NEURO |
| COND_TENSION_HEADACHE | Tension Headache | Tension-type headache | G44.2 | ORGAN_NEURO |
| COND_CLUSTER_HEADACHE | Cluster Headache | Cluster headache | G44.0 | ORGAN_NEURO |
| COND_SEIZURE_DISORDER | Seizure Disorder | Epilepsy | G40 | ORGAN_NEURO |
| COND_EPILEPSY | Epilepsy | Epilepsy | G40 | COND_SEIZURE_DISORDER |
| COND_NEUROPATHY | Neuropathy | Peripheral neuropathy | G60-G65 | ORGAN_NEURO |
| COND_NEUROPATHY_PERIPHERAL | Peripheral Neuropathy | Peripheral nerve disease | G60-G62 | COND_NEUROPATHY |
| COND_PARKINSONS | Parkinson's Disease | PD | G20 | ORGAN_NEURO |
| COND_MS | Multiple Sclerosis | MS | G35 | ORGAN_NEURO |
| COND_ALS | ALS | Amyotrophic lateral sclerosis | G12.21 | ORGAN_NEURO |
| COND_DEMENTIA | Dementia | Dementia | F00-F03, G30 | ORGAN_NEURO, ORGAN_PSYCH |
| COND_ALZHEIMERS | Alzheimer's Disease | AD | G30 | COND_DEMENTIA |
| COND_DEMENTIA_VASCULAR | Vascular Dementia | Vascular dementia | F01 | COND_DEMENTIA |
| COND_DEMENTIA_LEWY | Lewy Body Dementia | DLB | G31.83 | COND_DEMENTIA |
| COND_MCI | Mild Cognitive Impairment | MCI | G31.84 | ORGAN_NEURO |
| COND_VERTIGO | Vertigo | Vertigo | R42, H81 | ORGAN_NEURO, ORGAN_ENT |
| COND_BPPV | BPPV | Benign positional vertigo | H81.1 | COND_VERTIGO |
| COND_MENIERES | Meniere's Disease | Meniere's | H81.0 | COND_VERTIGO |
| COND_RESTLESS_LEGS | Restless Legs Syndrome | RLS | G25.81 | ORGAN_NEURO |
| COND_TREMOR | Tremor | Tremor | G25.0-G25.2 | ORGAN_NEURO |
| COND_MYASTHENIA_GRAVIS | Myasthenia Gravis | Myasthenia gravis | G70.0 | ORGAN_NEURO |
| COND_ESSENTIAL_TREMOR | Essential Tremor | ET | G25.0 | COND_TREMOR |
| **Psychiatric** |
| COND_DEPRESSION | Depression | Major depressive disorder | F32-F33 | ORGAN_PSYCH |
| COND_DEPRESSION_MAJOR | Major Depression | MDD | F32-F33 | COND_DEPRESSION |
| COND_DEPRESSION_PERSISTENT | Persistent Depression | Dysthymia | F34.1 | COND_DEPRESSION |
| COND_ANXIETY | Anxiety | Anxiety disorders | F40-F41 | ORGAN_PSYCH |
| COND_GAD | Generalized Anxiety Disorder | GAD | F41.1 | COND_ANXIETY |
| COND_PANIC_DISORDER | Panic Disorder | Panic disorder | F41.0 | COND_ANXIETY |
| COND_SOCIAL_ANXIETY | Social Anxiety Disorder | Social phobia | F40.1 | COND_ANXIETY |
| COND_PTSD | PTSD | Post-traumatic stress disorder | F43.1 | ORGAN_PSYCH |
| COND_OCD | OCD | Obsessive-compulsive disorder | F42 | ORGAN_PSYCH |
| COND_BIPOLAR | Bipolar Disorder | Bipolar disorder | F31 | ORGAN_PSYCH |
| COND_SCHIZOPHRENIA | Schizophrenia | Schizophrenia | F20 | ORGAN_PSYCH |
| COND_ADHD | ADHD | Attention deficit hyperactivity | F90 | ORGAN_PSYCH |
| COND_INSOMNIA | Insomnia | Insomnia | G47.0, F51.0 | ORGAN_PSYCH |
| COND_SUBSTANCE_USE | Substance Use Disorder | SUD | F10-F19 | ORGAN_PSYCH |
| COND_ALCOHOL_USE | Alcohol Use Disorder | AUD | F10 | COND_SUBSTANCE_USE |
| COND_OPIOID_USE | Opioid Use Disorder | OUD | F11 | COND_SUBSTANCE_USE |
| COND_TOBACCO_USE | Tobacco Use Disorder | Smoking | F17 | COND_SUBSTANCE_USE |
| COND_EATING_DISORDER | Eating Disorder | Eating disorders | F50 | ORGAN_PSYCH |
| **Musculoskeletal** |
| COND_ARTHRITIS | Arthritis | Joint inflammation | M05-M19 | ORGAN_MSK |
| COND_OA | Osteoarthritis | OA | M15-M19 | COND_ARTHRITIS |
| COND_RA | Rheumatoid Arthritis | RA | M05-M06 | COND_ARTHRITIS |
| COND_GOUT | Gout | Gout | M10 | COND_ARTHRITIS |
| COND_PSORIATIC_ARTHRITIS | Psoriatic Arthritis | PsA | L40.5, M07 | COND_ARTHRITIS |
| COND_ANKYLOSING_SPONDYLITIS | Ankylosing Spondylitis | AS | M45 | COND_ARTHRITIS |
| COND_LUPUS | Lupus | Systemic lupus erythematosus (SLE) | M32 | ORGAN_IMMUNE, ORGAN_MSK |
| COND_VASCULITIS | Vasculitis | Vasculitis, incl. Kawasaki and giant cell arteritis | M30-M31 | ORGAN_IMMUNE, ORGAN_VASCULAR |
| COND_BACK_PAIN | Back Pain | Back pain | M54 | ORGAN_MSK |
| COND_BACK_PAIN_ACUTE | Acute Back Pain | Acute LBP | M54.5 | COND_BACK_PAIN |
| COND_BACK_PAIN_CHRONIC | Chronic Back Pain | Chronic LBP | M54.5 | COND_BACK_PAIN |
| COND_RADICULOPATHY | Radiculopathy | Nerve root compression | M54.1 | ORGAN_MSK, ORGAN_NEURO |
| COND_SCIATICA | Sciatica | Sciatica | M54.3 | COND_RADICULOPATHY |
| COND_SPINAL_STENOSIS | Spinal Stenosis | Spinal stenosis | M48.0 | ORGAN_MSK |
| COND_DISC_DISEASE | Disc Disease | Intervertebral disc disorders | M50-M51 | ORGAN_MSK |
| COND_HERNIATED_DISC | Herniated Disc | Disc herniation | M51.1 | COND_DISC_DISEASE |
| COND_OSTEOPOROSIS | Osteoporosis | Osteoporosis | M80-M81 | ORGAN_MSK |
| COND_OSTEOPENIA | Osteopenia | Low bone density | M85.8 | ORGAN_MSK |
| COND_FRACTURE | Fracture | Bone fracture | S12-S92 | ORGAN_MSK |
| COND_FIBROMYALGIA | Fibromyalgia | Fibromyalgia | M79.7 | ORGAN_MSK |
| COND_CARPAL_TUNNEL | Carpal Tunnel Syndrome | CTS | G56.0 | ORGAN_MSK, ORGAN_NEURO |
| COND_ROTATOR_CUFF | Rotator Cuff Injury | Rotator cuff pathology | M75 | ORGAN_MSK |
| COND_TENDINITIS | Tendinitis | Tendinitis | M77 | ORGAN_MSK |
| COND_BURSITIS | Bursitis | Bursitis | M70-M71 | ORGAN_MSK |
| **Dermatologic** |
| COND_SKIN_DISEASE | Skin Disease | Dermatologic disorders | L00-L99 | ORGAN_DERM |
| COND_ECZEMA | Eczema | Atopic dermatitis | L20 | COND_SKIN_DISEASE |
| COND_PSORIASIS | Psoriasis | Psoriasis | L40 | COND_SKIN_DISEASE |
| COND_ACNE | Acne | Acne vulgaris | L70 | COND_SKIN_DISEASE |
| COND_ROSACEA | Rosacea | Rosacea | L71 | COND_SKIN_DISEASE |
| COND_URTICARIA | Urticaria | Hives | L50 | COND_SKIN_DISEASE |
| COND_ANGIOEDEMA | Angioedema | Deep swelling of skin/mucosa, incl. ACE-inhibitor induced | T78.3 | ORGAN_DERM, ORGAN_ALLERGY |
| COND_CELLULITIS | Cellulitis | Skin infection | L03 | COND_SKIN_DISEASE, ORGAN_INFECTIOUS |
| COND_WOUND | Wound | Wounds | T14, L89 | COND_SKIN_DISEASE |
| COND_PRESSURE_ULCER | Pressure Ulcer | Pressure injury | L89 | COND_WOUND |
| COND_FUNGAL_SKIN_INFECTION | Fungal Skin Infection | Ringworm, athlete's foot, tinea, nail fungus | B35-B36 | COND_SKIN_DISEASE, ORGAN_INFECTIOUS |
| COND_SCABIES | Scabies | Scabies | B86 | COND_SKIN_DISEASE, ORGAN_INFECTIOUS |
| COND_LICE | Lice | Pediculosis | B85 | COND_SKIN_DISEASE, ORGAN_INFECTIOUS |
| COND_IMPETIGO | Impetigo | Impetigo | L01 | COND_SKIN_DISEASE, ORGAN_INFECTIOUS |
| COND_ABSCESS | Abscess | Skin abscess, boil, carbuncle | L02 | COND_SKIN_DISEASE, ORGAN_INFECTIOUS |
| COND_BURN | Burn | Burns and scalds | T20-T32 | COND_WOUND |
| COND_VITILIGO | Vitiligo | Vitiligo | L80 | COND_SKIN_DISEASE |
| **Infectious** |
| COND_UTI | Urinary Tract Infection | UTI | N39.0 | ORGAN_INFECTIOUS, ORGAN_GU |
| COND_PYELONEPHRITIS | Pyelonephritis | Kidney infection | N10 | COND_UTI |
| COND_SEPSIS | Sepsis | Sepsis | A41, R65.2 | ORGAN_INFECTIOUS |
| COND_SEPTIC_SHOCK | Septic Shock | Septic shock | R65.21 | COND_SEPSIS |
| COND_COVID19 | COVID-19 | COVID-19 infection | U07.1 | ORGAN_INFECTIOUS |
| COND_INFLUENZA | Influenza | Flu | J09-J11 | ORGAN_INFECTIOUS |
| COND_HIV | HIV/AIDS | HIV infection | B20-B24 | ORGAN_INFECTIOUS |
| COND_TB | Tuberculosis | TB | A15-A19 | ORGAN_INFECTIOUS |
| COND_TB_LATENT | Latent Tuberculosis | TB infection without active disease | Z22.7 | COND_TB |
| COND_TB_DRUG_RESISTANT | Drug-Resistant Tuberculosis | MDR-TB, XDR-TB | A15, Z16.3 | COND_TB |
| COND_TB_EXTRAPULMONARY | Extrapulmonary Tuberculosis | TB outside the lungs | A17-A19 | COND_TB |
| COND_CLOSTRIDIUM_DIFFICILE | C. difficile Infection | CDI | A04.7 | ORGAN_INFECTIOUS, ORGAN_GI |
| COND_MRSA | MRSA Infection | MRSA | A49.02 | ORGAN_INFECTIOUS |
| COND_OSTEOMYELITIS | Osteomyelitis | Bone infection | M86 | ORGAN_INFECTIOUS, ORGAN_MSK |
| COND_ENDOCARDITIS | Endocarditis | Infective endocarditis | I33 | ORGAN_INFECTIOUS, ORGAN_CARDIAC |
| COND_MENINGITIS | Meningitis | Meningitis | G00-G03 | ORGAN_INFECTIOUS, ORGAN_NEURO |
| COND_ENCEPHALITIS | Encephalitis | Encephalitis | G04 | ORGAN_INFECTIOUS, ORGAN_NEURO |
| COND_HERPES_ZOSTER | Herpes Zoster | Shingles | B02 | ORGAN_INFECTIOUS |
| COND_LYME | Lyme Disease | Lyme disease | A69.2 | ORGAN_INFECTIOUS |
| COND_MALARIA | Malaria | Plasmodium infection | B50-B54 | ORGAN_INFECTIOUS |
| COND_MALARIA_SEVERE | Severe Malaria | Cerebral or complicated malaria | B50.0, B50.8 | COND_MALARIA |
| COND_DENGUE | Dengue | Dengue fever | A90 | ORGAN_INFECTIOUS |
| COND_DENGUE_SEVERE | Severe Dengue | Dengue haemorrhagic fever or shock | A91 | COND_DENGUE |
| COND_CHIKUNGUNYA | Chikungunya | Chikungunya virus disease | A92.0 | ORGAN_INFECTIOUS, ORGAN_MSK |
| COND_YELLOW_FEVER | Yellow Fever | Yellow fever | A95 | ORGAN_INFECTIOUS |
| COND_TYPHOID | Typhoid | Typhoid and paratyphoid (enteric) fever | A01 | ORGAN_INFECTIOUS, ORGAN_GI |
| COND_CHOLERA | Cholera | Vibrio cholerae infection | A00 | ORGAN_INFECTIOUS, ORGAN_GI |
| COND_GASTROENTERITIS | Gastroenteritis | Infectious gastroenteritis, dysentery, food poisoning | A02-A09 | ORGAN_INFECTIOUS, ORGAN_GI |
| COND_AMOEBIASIS | Amoebiasis | Entamoeba histolytica infection | A06 | ORGAN_INFECTIOUS, ORGAN_GI |
| COND_GIARDIASIS | Giardiasis | Giardia infection | A07.1 | ORGAN_INFECTIOUS, ORGAN_GI |
| COND_HELMINTHIASIS | Intestinal Worms | Roundworm, hookworm, whipworm, tapeworm, pinworm | B65-B83 | ORGAN_INFECTIOUS, ORGAN_GI |
| COND_SCHISTOSOMIASIS | Schistosomiasis | Bilharzia | B65 | ORGAN_INFECTIOUS |
| COND_FILARIASIS | Lymphatic Filariasis | Filarial infection, elephantiasis | B74 | ORGAN_INFECTIOUS |
| COND_LEISHMANIASIS | Leishmaniasis | Visceral (kala-azar) or cutaneous leishmaniasis | B55 | ORGAN_INFECTIOUS |
| COND_CHAGAS | Chagas Disease | Trypanosoma cruzi infection | B57 | ORGAN_INFECTIOUS, ORGAN_CARDIAC |
| COND_LEPROSY | Leprosy | Hansen's disease | A30 | ORGAN_INFECTIOUS, ORGAN_DERM |
| COND_LEPTOSPIROSIS | Leptospirosis | Leptospira infection | A27 | ORGAN_INFECTIOUS |
| COND_RICKETTSIAL | Rickettsial Disease | Scrub typhus, typhus, spotted fever | A75-A79 | ORGAN_INFECTIOUS |
| COND_RABIES | Rabies | Rabies | A82 | ORGAN_INFECTIOUS, ORGAN_NEURO |
| COND_TETANUS | Tetanus | Tetanus, incl. neonatal | A33-A35 | ORGAN_INFECTIOUS, ORGAN_NEURO |
| COND_DIPHTHERIA | Diphtheria | Diphtheria | A36 | ORGAN_INFECTIOUS |
| COND_PERTUSSIS | Pertussis | Whooping cough | A37 | ORGAN_INFECTIOUS, ORGAN_RESPIRATORY |
| COND_POLIO | Poliomyelitis | Polio and post-polio sequelae | A80, B91 | ORGAN_INFECTIOUS, ORGAN_NEURO |
| COND_MEASLES | Measles | Measles | B05 | ORGAN_INFECTIOUS |
| COND_MUMPS | Mumps | Mumps | B26 | ORGAN_INFECTIOUS |
| COND_RUBELLA | Rubella | German measles | B06 | ORGAN_INFECTIOUS |
| COND_VARICELLA | Chickenpox | Varicella | B01 | ORGAN_INFECTIOUS |
| COND_HERPES_SIMPLEX | Herpes Simplex | Oral or genital herpes | B00, A60 | ORGAN_INFECTIOUS |
| COND_CANDIDIASIS | Candidiasis | Oral or vaginal thrush, invasive candidiasis | B37 | ORGAN_INFECTIOUS |
| COND_STI | Sexually Transmitted Infection | Sexually transmitted infections | A50-A64 | ORGAN_INFECTIOUS, ORGAN_GU |
| COND_SYPHILIS | Syphilis | Syphilis, incl. congenital | A50-A53 | COND_STI |
| COND_GONORRHEA | Gonorrhea | Gonococcal infection | A54 | COND_STI |
| COND_CHLAMYDIA | Chlamydia | Chlamydial genital infection | A55-A56 | COND_STI |
| COND_RHEUMATIC_FEVER | Rheumatic Fever | Acute rheumatic fever | I00-I02 | ORGAN_INFECTIOUS, ORGAN_CARDIAC |
| **GU/Reproductive** |
| COND_BPH | Benign Prostatic Hyperplasia | BPH | N40 | ORGAN_GU |
| COND_ERECTILE_DYSFUNCTION | Erectile Dysfunction | ED | N52 | ORGAN_GU |
| COND_INCONTINENCE | Urinary Incontinence | Incontinence | N39.3-N39.4 | ORGAN_GU |
| COND_OVERACTIVE_BLADDER | Overactive Bladder | OAB | N32.81 | ORGAN_GU |
| COND_MENOPAUSE | Menopause | Menopausal symptoms | N95 | ORGAN_REPRODUCTIVE |
| COND_PCOS | Polycystic Ovary Syndrome | PCOS | E28.2 | ORGAN_REPRODUCTIVE |
| COND_ENDOMETRIOSIS | Endometriosis | Endometriosis | N80 | ORGAN_REPRODUCTIVE |
| COND_UTERINE_FIBROIDS | Uterine Fibroids | Leiomyoma | D25 | ORGAN_REPRODUCTIVE |
| COND_INFERTILITY | Infertility | Female or male infertility | N46, N97 | ORGAN_REPRODUCTIVE |
| **Pregnancy/Childbirth** |
| COND_PREGNANCY | Pregnancy | Current pregnancy | Z33, Z34, O00-O9A | ORGAN_PREGNANCY |
| COND_HIGH_RISK_PREGNANCY | High-Risk Pregnancy | Pregnancy needing closer supervision | O09 | COND_PREGNANCY |
| COND_PREGNANCY_HYPERTENSION | Gestational Hypertension | Pregnancy-induced hypertension | O13 | COND_PREGNANCY, COND_HYPERTENSION |
| COND_PREECLAMPSIA | Pre-eclampsia | Pre-eclampsia, HELLP syndrome | O14 | COND_PREGNANCY_HYPERTENSION |
| COND_ECLAMPSIA | Eclampsia | Eclampsia | O15 | COND_PREGNANCY_HYPERTENSION |
| COND_HYPEREMESIS | Hyperemesis Gravidarum | Severe vomiting in pregnancy | O21 | COND_PREGNANCY |
| COND_PLACENTAL_DISORDER | Placental Disorder | Placenta praevia, placental abruption, accreta | O43-O45 | COND_PREGNANCY |
| COND_PRETERM_LABOR | Preterm Labor | Labor before 37 weeks | O60 | COND_PREGNANCY |
| COND_ECTOPIC_PREGNANCY | Ectopic Pregnancy | Pregnancy outside the uterus | O00 | ORGAN_PREGNANCY |
| COND_MISCARRIAGE | Pregnancy Loss | Miscarriage, stillbirth, abortion | O02-O08 | ORGAN_PREGNANCY |
| COND_POSTPARTUM_HEMORRHAGE | Postpartum Hemorrhage | Heavy bleeding after birth | O72 | ORGAN_PREGNANCY |
| COND_POSTPARTUM_DEPRESSION | Postpartum Depression | Perinatal depression | F53 | COND_DEPRESSION, ORGAN_PREGNANCY |
| COND_LACTATION | Breastfeeding | Currently breastfeeding | Z39.1 | ORGAN_PREGNANCY |
| COND_MASTITIS | Mastitis | Breast infection or inflammation | N61, O91 | ORGAN_REPRODUCTIVE, ORGAN_INFECTIOUS |
| **Newborn/Child** |
| COND_PRETERM_BIRTH | Born Preterm | Infant born before 37 weeks | P07.3 | ORGAN_GENERAL |
| COND_LOW_BIRTH_WEIGHT | Low Birth Weight | Birth weight under 2500 g | P07.0-P07.1 | ORGAN_GENERAL |
| COND_NEONATAL_JAUNDICE | Neonatal Jaundice | Newborn jaundice | P55-P59 | ORGAN_HEPATIC |
| COND_NEONATAL_SEPSIS | Neonatal Sepsis | Sepsis in a newborn | P36 | COND_SEPSIS |
| COND_BIRTH_ASPHYXIA | Birth Asphyxia | Birth asphyxia, hypoxic-ischaemic encephalopathy | P21, P91.6 | ORGAN_NEURO |
| COND_CONGENITAL_ANOMALY | Congenital Anomaly | Birth defects, incl. cleft lip and neural tube defects | Q00-Q89 | ORGAN_GENERAL |
| COND_CONGENITAL_HEART_DISEASE | Congenital Heart Disease | Heart defect present at birth | Q20-Q28 | COND_CONGENITAL_ANOMALY, ORGAN_CARDIAC |
| COND_DOWN_SYNDROME | Down Syndrome | Trisomy 21 | Q90 | ORGAN_GENERAL |
| COND_STUNTING | Stunting | Low height for age, failure to thrive | E45, R62 | COND_MALNUTRITION |
| COND_WASTING | Acute Malnutrition | Wasting, marasmus, kwashiorkor (MAM, SAM) | E40-E44 | COND_MALNUTRITION |
| COND_DEVELOPMENTAL_DELAY | Developmental Delay | Developmental delay, intellectual disability | F70-F89, R62.0 | ORGAN_NEURO |
| COND_AUTISM | Autism | Autism spectrum disorder | F84.0 | ORGAN_NEURO, ORGAN_PSYCH |
| COND_CEREBRAL_PALSY | Cerebral Palsy | Cerebral palsy | G80 | ORGAN_NEURO |
| COND_FEBRILE_SEIZURE | Febrile Seizure | Seizure with fever in a child | R56.0 | ORGAN_NEURO |
| COND_BRONCHIOLITIS | Bronchiolitis | Bronchiolitis, RSV | J21 | ORGAN_RESPIRATORY, ORGAN_INFECTIOUS |
| COND_CROUP | Croup | Croup | J05.0 | ORGAN_RESPIRATORY, ORGAN_INFECTIOUS |
| **Eye** |
| COND_CATARACT | Cataract | Cataract | H25-H28 | ORGAN_OPHTHALMIC |
| COND_GLAUCOMA | Glaucoma | Glaucoma | H40-H42 | ORGAN_OPHTHALMIC |
| COND_CONJUNCTIVITIS | Conjunctivitis | Pink eye, incl. neonatal | H10 | ORGAN_OPHTHALMIC |
| COND_TRACHOMA | Trachoma | Trachoma | A71 | ORGAN_OPHTHALMIC, ORGAN_INFECTIOUS |
| COND_MACULAR_DEGENERATION | Macular Degeneration | AMD | H35.3 | ORGAN_OPHTHALMIC |
| COND_REFRACTIVE_ERROR | Refractive Error | Myopia, hyperopia, astigmatism, presbyopia | H52 | ORGAN_OPHTHALMIC |
| COND_VISION_IMPAIRMENT | Vision Impairment | Low vision, blindness | H54 | ORGAN_OPHTHALMIC |
| **Ear/Nose/Throat/Dental** |
| COND_OTITIS_MEDIA | Otitis Media | Middle ear infection | H65-H67 | ORGAN_ENT, ORGAN_INFECTIOUS |
| COND_OTITIS_EXTERNA | Otitis Externa | Outer ear infection | H60 | ORGAN_ENT, ORGAN_INFECTIOUS |
| COND_PHARYNGITIS | Pharyngitis | Sore throat, incl. streptococcal | J02 | ORGAN_ENT, ORGAN_INFECTIOUS |
| COND_TONSILLITIS | Tonsillitis | Tonsillitis | J03, J35 | ORGAN_ENT, ORGAN_INFECTIOUS |
| COND_URTI | Upper Respiratory Infection | Common cold, upper respiratory infection | J00, J06 | ORGAN_ENT, ORGAN_RESPIRATORY, ORGAN_INFECTIOUS |
| COND_HEARING_IMPAIRMENT | Hearing Impairment | Hearing loss, deafness | H90-H91 | ORGAN_ENT |
| COND_DENTAL_DISEASE | Dental Disease | Tooth decay, gum disease, dental abscess | K02-K05 | ORGAN_ENT |
| **Injury/Allergy/Poisoning** |
| COND_ANAPHYLAXIS | Anaphylaxis | Severe systemic allergic reaction | T78.2 | ORGAN_ALLERGY |
| COND_HEAD_INJURY | Head Injury | Concussion, traumatic brain injury | S00-S09 | ORGAN_NEURO |
| COND_SNAKEBITE | Snakebite | Snake envenoming | T63.0 | ORGAN_GENERAL |
| COND_ANIMAL_BITE | Animal Bite | Dog, cat or other animal bite | W53-W55 | COND_WOUND |
| COND_POISONING | Poisoning | Poisoning or overdose, incl. pesticides | T36-T65 | ORGAN_GENERAL |
| **Other** |
| COND_FALL | Fall | Fall history | W00-W19 | ORGAN_GENERAL |
| COND_FALL_RISK | Fall Risk | Risk of falling | Z91.81 | ORGAN_GENERAL |
| COND_FRAILTY | Frailty | Frailty syndrome | R54 | ORGAN_GENERAL |
| COND_DEHYDRATION | Dehydration | Dehydration | E86 | ORGAN_GENERAL |
| COND_MALNUTRITION | Malnutrition | Malnutrition | E40-E46 | ORGAN_NUTRITIONAL |
| COND_CHRONIC_PAIN | Chronic Pain | Chronic pain syndrome | G89.2 | ORGAN_GENERAL |
| COND_FATIGUE | Fatigue | Chronic fatigue | R53 | ORGAN_GENERAL |
| COND_OTHER | Other Condition | Unclassified condition | — | — |

---

## Axis 8: SYMPTOM CLASSES (SYMPTOM_*)

| Tag ID | Display Name | Definition | Associated Organs |
|--------|--------------|------------|-------------------|
| **Constitutional** |
| SYMPTOM_FEVER | Fever | Elevated body temperature | ORGAN_GENERAL, ORGAN_INFECTIOUS |
| SYMPTOM_CHILLS | Chills | Shaking, rigors | ORGAN_GENERAL |
| SYMPTOM_NIGHT_SWEATS | Night Sweats | Nocturnal diaphoresis | ORGAN_GENERAL |
| SYMPTOM_FATIGUE | Fatigue | Tiredness, exhaustion | ORGAN_GENERAL |
| SYMPTOM_WEAKNESS | Weakness | Generalized weakness | ORGAN_GENERAL, ORGAN_MSK |
| SYMPTOM_MALAISE | Malaise | General discomfort | ORGAN_GENERAL |
| SYMPTOM_WEIGHT_LOSS | Weight Loss | Unintentional weight loss | ORGAN_GENERAL, ORGAN_GI |
| SYMPTOM_WEIGHT_GAIN | Weight Gain | Weight gain | ORGAN_GENERAL |
| SYMPTOM_APPETITE_LOSS | Loss of Appetite | Anorexia | ORGAN_GI, ORGAN_GENERAL |
| SYMPTOM_APPETITE_INCREASED | Increased Appetite | Polyphagia | ORGAN_GENERAL |
| **Cardiovascular** |
| SYMPTOM_CHEST_PAIN | Chest Pain | Thoracic pain | ORGAN_CARDIAC, ORGAN_RESPIRATORY |
| SYMPTOM_CHEST_PRESSURE | Chest Pressure | Chest tightness/pressure | ORGAN_CARDIAC |
| SYMPTOM_PALPITATIONS | Palpitations | Heart racing, fluttering | ORGAN_CARDIAC |
| SYMPTOM_DIAPHORESIS | Diaphoresis | Profuse sweating | ORGAN_CARDIAC, ORGAN_GENERAL |
| SYMPTOM_DYSPNEA_EXERTIONAL | Exertional Dyspnea | DOE | ORGAN_CARDIAC, ORGAN_RESPIRATORY |
| SYMPTOM_ORTHOPNEA | Orthopnea | Dyspnea lying flat | ORGAN_CARDIAC |
| SYMPTOM_PND | Paroxysmal Nocturnal Dyspnea | PND | ORGAN_CARDIAC |
| SYMPTOM_EDEMA | Edema | Swelling | ORGAN_CARDIAC, ORGAN_VASCULAR |
| SYMPTOM_LEG_SWELLING | Leg Swelling | Lower extremity edema | ORGAN_CARDIAC, ORGAN_VASCULAR |
| SYMPTOM_SYNCOPE | Syncope | Fainting, loss of consciousness | ORGAN_CARDIAC, ORGAN_NEURO |
| SYMPTOM_PRESYNCOPE | Presyncope | Near fainting | ORGAN_CARDIAC, ORGAN_NEURO |
| SYMPTOM_CLAUDICATION | Claudication | Leg pain with walking | ORGAN_VASCULAR |
| **Respiratory** |
| SYMPTOM_SHORTNESS_OF_BREATH | Shortness of Breath | Dyspnea | ORGAN_RESPIRATORY |
| SYMPTOM_COUGH | Cough | Coughing | ORGAN_RESPIRATORY |
| SYMPTOM_COUGH_PRODUCTIVE | Productive Cough | Cough with sputum | ORGAN_RESPIRATORY |
| SYMPTOM_COUGH_DRY | Dry Cough | Non-productive cough | ORGAN_RESPIRATORY |
| SYMPTOM_HEMOPTYSIS | Hemoptysis | Coughing blood | ORGAN_RESPIRATORY |
| SYMPTOM_WHEEZING | Wheezing | Wheezing sounds | ORGAN_RESPIRATORY |
| SYMPTOM_STRIDOR | Stridor | High-pitched breathing | ORGAN_RESPIRATORY |
| SYMPTOM_CHEST_TIGHTNESS | Chest Tightness | Chest constriction | ORGAN_RESPIRATORY |
| SYMPTOM_SORE_THROAT | Sore Throat | Pharyngitis | ORGAN_ENT |
| SYMPTOM_NASAL_CONGESTION | Nasal Congestion | Stuffy nose | ORGAN_ENT |
| SYMPTOM_RHINORRHEA | Rhinorrhea | Runny nose | ORGAN_ENT |
| SYMPTOM_SNEEZING | Sneezing | Sneezing | ORGAN_ENT |
| SYMPTOM_SNORING | Snoring | Snoring | ORGAN_ENT, ORGAN_RESPIRATORY |
| **Gastrointestinal** |
| SYMPTOM_ABDOMINAL_PAIN | Abdominal Pain | Belly pain | ORGAN_GI |
| SYMPTOM_EPIGASTRIC_PAIN | Epigastric Pain | Upper abdominal pain | ORGAN_GI |
| SYMPTOM_RUQ_PAIN | Right Upper Quadrant Pain | RUQ pain | ORGAN_GI, ORGAN_HEPATIC |
| SYMPTOM_LLQ_PAIN | Left Lower Quadrant Pain | LLQ pain | ORGAN_GI |
| SYMPTOM_RLQ_PAIN | Right Lower Quadrant Pain | RLQ pain | ORGAN_GI |
| SYMPTOM_NAUSEA | Nausea | Feeling sick to stomach | ORGAN_GI |
| SYMPTOM_VOMITING | Vomiting | Throwing up | ORGAN_GI |
| SYMPTOM_NAUSEA_VOMITING | Nausea/Vomiting | N/V | ORGAN_GI |
| SYMPTOM_DIARRHEA | Diarrhea | Loose stools | ORGAN_GI |
| SYMPTOM_CONSTIPATION | Constipation | Difficulty passing stool | ORGAN_GI |
| SYMPTOM_BLOATING | Bloating | Abdominal distension | ORGAN_GI |
| SYMPTOM_HEARTBURN | Heartburn | Reflux symptoms | ORGAN_GI |
| SYMPTOM_DYSPHAGIA | Dysphagia | Difficulty swallowing | ORGAN_GI, ORGAN_ENT |
| SYMPTOM_ODYNOPHAGIA | Odynophagia | Painful swallowing | ORGAN_GI, ORGAN_ENT |
| SYMPTOM_HEMATEMESIS | Hematemesis | Vomiting blood | ORGAN_GI |
| SYMPTOM_MELENA | Melena | Black tarry stool | ORGAN_GI |
| SYMPTOM_HEMATOCHEZIA | Hematochezia | Blood in stool | ORGAN_GI |
| SYMPTOM_JAUNDICE | Jaundice | Yellow skin/eyes | ORGAN_HEPATIC |
| SYMPTOM_RECTAL_PAIN | Rectal Pain | Rectal/anal pain | ORGAN_GI |
| **Genitourinary** |
| SYMPTOM_DYSURIA | Dysuria | Painful urination | ORGAN_GU |
| SYMPTOM_URINARY_FREQUENCY | Urinary Frequency | Frequent urination | ORGAN_GU |
| SYMPTOM_URINARY_URGENCY | Urinary Urgency | Urgent need to urinate | ORGAN_GU |
| SYMPTOM_NOCTURIA | Nocturia | Nighttime urination | ORGAN_GU |
| SYMPTOM_HEMATURIA | Hematuria | Blood in urine | ORGAN_GU |
| SYMPTOM_URINARY_HESITANCY | Urinary Hesitancy | Difficulty starting urine | ORGAN_GU |
| SYMPTOM_URINARY_RETENTION | Urinary Retention | Inability to urinate | ORGAN_GU |
| SYMPTOM_INCONTINENCE | Urinary Incontinence | Loss of bladder control | ORGAN_GU |
| SYMPTOM_FLANK_PAIN | Flank Pain | Side/back pain | ORGAN_RENAL |
| SYMPTOM_PELVIC_PAIN | Pelvic Pain | Pelvic discomfort | ORGAN_GU, ORGAN_REPRODUCTIVE |
| SYMPTOM_VAGINAL_DISCHARGE | Vaginal Discharge | Vaginal discharge | ORGAN_REPRODUCTIVE |
| SYMPTOM_VAGINAL_BLEEDING | Vaginal Bleeding | Abnormal vaginal bleeding | ORGAN_REPRODUCTIVE |
| **Neurological** |
| SYMPTOM_HEADACHE | Headache | Head pain | ORGAN_NEURO |
| SYMPTOM_HEADACHE_SEVERE | Severe Headache | Worst headache of life | ORGAN_NEURO |
| SYMPTOM_MIGRAINE | Migraine Headache | Migraine symptoms | ORGAN_NEURO |
| SYMPTOM_DIZZINESS | Dizziness | Lightheadedness | ORGAN_NEURO |
| SYMPTOM_VERTIGO | Vertigo | Room spinning | ORGAN_NEURO, ORGAN_ENT |
| SYMPTOM_NUMBNESS | Numbness | Loss of sensation | ORGAN_NEURO |
| SYMPTOM_TINGLING | Tingling | Paresthesias | ORGAN_NEURO |
| SYMPTOM_NUMBNESS_TINGLING | Numbness/Tingling | Paresthesias | ORGAN_NEURO |
| SYMPTOM_TREMOR | Tremor | Shaking | ORGAN_NEURO |
| SYMPTOM_SEIZURE | Seizure | Convulsion | ORGAN_NEURO |
| SYMPTOM_CONFUSION | Confusion | Mental status change | ORGAN_NEURO |
| SYMPTOM_MEMORY_LOSS | Memory Loss | Forgetfulness | ORGAN_NEURO |
| SYMPTOM_DIFFICULTY_SPEAKING | Difficulty Speaking | Dysarthria/aphasia | ORGAN_NEURO |
| SYMPTOM_VISION_CHANGE | Vision Change | Visual disturbance | ORGAN_NEURO, ORGAN_OPHTHALMIC |
| SYMPTOM_DOUBLE_VISION | Double Vision | Diplopia | ORGAN_NEURO, ORGAN_OPHTHALMIC |
| SYMPTOM_BALANCE_PROBLEM | Balance Problem | Unsteady gait | ORGAN_NEURO |
| SYMPTOM_WEAKNESS_FOCAL | Focal Weakness | Weakness in specific area | ORGAN_NEURO |
| SYMPTOM_LOSS_OF_CONSCIOUSNESS | Loss of Consciousness | LOC | ORGAN_NEURO |
| **Musculoskeletal** |
| SYMPTOM_JOINT_PAIN | Joint Pain | Arthralgia | ORGAN_MSK |
| SYMPTOM_MUSCLE_PAIN | Muscle Pain | Myalgia | ORGAN_MSK |
| SYMPTOM_BACK_PAIN | Back Pain | Dorsalgia | ORGAN_MSK |
| SYMPTOM_NECK_PAIN | Neck Pain | Cervicalgia | ORGAN_MSK |
| SYMPTOM_SHOULDER_PAIN | Shoulder Pain | Shoulder pain | ORGAN_MSK |
| SYMPTOM_KNEE_PAIN | Knee Pain | Knee pain | ORGAN_MSK |
| SYMPTOM_HIP_PAIN | Hip Pain | Hip pain | ORGAN_MSK |
| SYMPTOM_JOINT_SWELLING | Joint Swelling | Articular swelling | ORGAN_MSK |
| SYMPTOM_JOINT_STIFFNESS | Joint Stiffness | Morning stiffness | ORGAN_MSK |
| SYMPTOM_MUSCLE_WEAKNESS | Muscle Weakness | Myasthenia | ORGAN_MSK |
| SYMPTOM_MUSCLE_CRAMPS | Muscle Cramps | Cramping | ORGAN_MSK |
| SYMPTOM_LIMITED_ROM | Limited Range of Motion | Decreased mobility | ORGAN_MSK |
| **Dermatologic** |
| SYMPTOM_RASH | Rash | Skin eruption | ORGAN_DERM |
| SYMPTOM_ITCHING | Itching | Pruritus | ORGAN_DERM |
| SYMPTOM_SKIN_LESION | Skin Lesion | Cutaneous lesion | ORGAN_DERM |
| SYMPTOM_BRUISING | Bruising | Easy bruising | ORGAN_DERM, ORGAN_HEME |
| SYMPTOM_SKIN_DRY | Dry Skin | Xerosis | ORGAN_DERM |
| SYMPTOM_HAIR_LOSS | Hair Loss | Alopecia | ORGAN_DERM |
| SYMPTOM_NAIL_CHANGES | Nail Changes | Nail abnormalities | ORGAN_DERM |
| **Psychiatric** |
| SYMPTOM_DEPRESSED_MOOD | Depressed Mood | Low mood | ORGAN_PSYCH |
| SYMPTOM_ANXIETY | Anxiety | Anxious feelings | ORGAN_PSYCH |
| SYMPTOM_PANIC | Panic | Panic attacks | ORGAN_PSYCH |
| SYMPTOM_INSOMNIA | Insomnia | Difficulty sleeping | ORGAN_PSYCH |
| SYMPTOM_HYPERSOMNIA | Hypersomnia | Excessive sleepiness | ORGAN_PSYCH |
| SYMPTOM_ANHEDONIA | Anhedonia | Loss of interest | ORGAN_PSYCH |
| SYMPTOM_IRRITABILITY | Irritability | Irritable mood | ORGAN_PSYCH |
| SYMPTOM_DIFFICULTY_CONCENTRATING | Difficulty Concentrating | Poor concentration | ORGAN_PSYCH |
| SYMPTOM_SUICIDAL_IDEATION | Suicidal Ideation | Thoughts of self-harm | ORGAN_PSYCH |
| SYMPTOM_HALLUCINATIONS | Hallucinations | Sensory hallucinations | ORGAN_PSYCH |
| **ENT/Eyes** |
| SYMPTOM_EAR_PAIN | Ear Pain | Otalgia | ORGAN_ENT |
| SYMPTOM_HEARING_LOSS | Hearing Loss | Decreased hearing | ORGAN_ENT |
| SYMPTOM_TINNITUS | Tinnitus | Ringing in ears | ORGAN_ENT |
| SYMPTOM_EYE_PAIN | Eye Pain | Ocular pain | ORGAN_OPHTHALMIC |
| SYMPTOM_RED_EYE | Red Eye | Conjunctival injection | ORGAN_OPHTHALMIC |
| SYMPTOM_EYE_DISCHARGE | Eye Discharge | Ocular discharge | ORGAN_OPHTHALMIC |
| SYMPTOM_BLURRED_VISION | Blurred Vision | Visual blurring | ORGAN_OPHTHALMIC |
| SYMPTOM_VISION_LOSS | Vision Loss | Decreased vision | ORGAN_OPHTHALMIC |
| SYMPTOM_PHOTOPHOBIA | Photophobia | Light sensitivity | ORGAN_OPHTHALMIC |
| **General Pain** |
| SYMPTOM_PAIN_GENERAL | General Pain | Non-specific pain | ORGAN_GENERAL |
| SYMPTOM_PAIN_ACUTE | Acute Pain | New onset pain | ORGAN_GENERAL |
| SYMPTOM_PAIN_CHRONIC | Chronic Pain | Long-standing pain | ORGAN_GENERAL |
| SYMPTOM_OTHER | Other Symptom | Unclassified symptom | — |

---

## Axis 9: PROCEDURE/EVENT CLASSES

### Procedures (PROC_*)

| Tag ID | Display Name | Definition | Associated Organs |
|--------|--------------|------------|-------------------|
| **Surgical** |
| PROC_SURGERY | Surgery | Surgical procedure | — |
| PROC_SURGERY_MAJOR | Major Surgery | Major surgical procedure | — |
| PROC_SURGERY_MINOR | Minor Surgery | Minor surgical procedure | — |
| PROC_SURGERY_CARDIAC | Cardiac Surgery | Heart surgery | ORGAN_CARDIAC |
| PROC_CABG | CABG | Coronary artery bypass graft | ORGAN_CARDIAC |
| PROC_VALVE_SURGERY | Valve Surgery | Heart valve surgery | ORGAN_CARDIAC |
| PROC_CARDIAC_CATH | Cardiac Catheterization | Heart cath | ORGAN_CARDIAC |
| PROC_PCI | PCI | Percutaneous coronary intervention | ORGAN_CARDIAC |
| PROC_PACEMAKER | Pacemaker Implantation | Pacemaker/ICD | ORGAN_CARDIAC |
| PROC_ABLATION | Ablation | Cardiac ablation | ORGAN_CARDIAC |
| PROC_CARDIOVERSION | Cardioversion | Electrical cardioversion | ORGAN_CARDIAC |
| PROC_SURGERY_VASCULAR | Vascular Surgery | Vascular procedure | ORGAN_VASCULAR |
| PROC_CAROTID_SURGERY | Carotid Surgery | CEA/CAS | ORGAN_VASCULAR |
| PROC_AAA_REPAIR | AAA Repair | Aneurysm repair | ORGAN_VASCULAR |
| PROC_SURGERY_THORACIC | Thoracic Surgery | Chest surgery | ORGAN_RESPIRATORY |
| PROC_LOBECTOMY | Lobectomy | Lung lobe removal | ORGAN_RESPIRATORY |
| PROC_SURGERY_ABDOMINAL | Abdominal Surgery | Abdominal procedure | ORGAN_GI |
| PROC_CHOLECYSTECTOMY | Cholecystectomy | Gallbladder removal | ORGAN_HEPATIC |
| PROC_APPENDECTOMY | Appendectomy | Appendix removal | ORGAN_GI |
| PROC_HERNIA_REPAIR | Hernia Repair | Hernia surgery | ORGAN_GI |
| PROC_COLECTOMY | Colectomy | Colon resection | ORGAN_GI |
| PROC_BARIATRIC | Bariatric Surgery | Weight loss surgery | ORGAN_GI |
| PROC_SURGERY_ORTHO | Orthopedic Surgery | Bone/joint surgery | ORGAN_MSK |
| PROC_JOINT_REPLACEMENT | Joint Replacement | Arthroplasty | ORGAN_MSK |
| PROC_TKR | Total Knee Replacement | TKR | ORGAN_MSK |
| PROC_THR | Total Hip Replacement | THR | ORGAN_MSK |
| PROC_SPINE_SURGERY | Spine Surgery | Back surgery | ORGAN_MSK |
| PROC_FRACTURE_REPAIR | Fracture Repair | ORIF | ORGAN_MSK |
| PROC_SURGERY_NEURO | Neurosurgery | Brain/spine surgery | ORGAN_NEURO |
| PROC_CRANIOTOMY | Craniotomy | Brain surgery | ORGAN_NEURO |
| PROC_SURGERY_UROLOGY | Urologic Surgery | GU surgery | ORGAN_GU |
| PROC_TURP | TURP | Prostate resection | ORGAN_GU |
| PROC_NEPHRECTOMY | Nephrectomy | Kidney removal | ORGAN_RENAL |
| PROC_CYSTOSCOPY | Cystoscopy | Bladder scope | ORGAN_GU |
| PROC_SURGERY_GYN | Gynecologic Surgery | GYN surgery | ORGAN_REPRODUCTIVE |
| PROC_HYSTERECTOMY | Hysterectomy | Uterus removal | ORGAN_REPRODUCTIVE |
| PROC_OOPHORECTOMY | Oophorectomy | Ovary removal | ORGAN_REPRODUCTIVE |
| PROC_CESAREAN | Cesarean Section | C-section | ORGAN_PREGNANCY |
| PROC_SURGERY_ENT | ENT Surgery | Head/neck surgery | ORGAN_ENT |
| PROC_TONSILLECTOMY | Tonsillectomy | Tonsil removal | ORGAN_ENT |
| PROC_THYROIDECTOMY | Thyroidectomy | Thyroid removal | ORGAN_ENDOCRINE |
| PROC_MASTECTOMY | Mastectomy | Breast removal | ORGAN_ONCOLOGIC |
| PROC_LUMPECTOMY | Lumpectomy | Breast-conserving surgery | ORGAN_ONCOLOGIC |
| **Endoscopic** |
| PROC_ENDOSCOPY | Endoscopy | Endoscopic procedure | — |
| PROC_EGD | EGD | Upper endoscopy | ORGAN_GI |
| PROC_COLONOSCOPY | Colonoscopy | Lower endoscopy | ORGAN_GI |
| PROC_ERCP | ERCP | Biliary endoscopy | ORGAN_HEPATIC |
| PROC_BRONCHOSCOPY | Bronchoscopy | Airway endoscopy | ORGAN_RESPIRATORY |
| PROC_LARYNGOSCOPY | Laryngoscopy | Larynx exam | ORGAN_ENT |
| **Imaging** |
| PROC_IMAGING | Imaging Study | Diagnostic imaging | — |
| PROC_IMAGING_CT | CT Scan | Computed tomography | — |
| PROC_IMAGING_MRI | MRI | Magnetic resonance imaging | — |
| PROC_IMAGING_XRAY | X-Ray | Radiograph | — |
| PROC_IMAGING_ULTRASOUND | Ultrasound | Sonography | — |
| PROC_IMAGING_PET | PET Scan | Positron emission tomography | — |
| PROC_IMAGING_NUCLEAR | Nuclear Medicine | Nuclear scan | — |
| PROC_ECHO | Echocardiogram | Heart ultrasound | ORGAN_CARDIAC |
| PROC_STRESS_TEST | Stress Test | Cardiac stress test | ORGAN_CARDIAC |
| PROC_ECG | Electrocardiogram | 12-lead ECG/EKG | ORGAN_CARDIAC |
| PROC_MAMMOGRAM | Mammogram | Breast imaging | — |
| PROC_DEXA | DEXA Scan | Bone density scan | ORGAN_MSK |
| **Biopsy** |
| PROC_BIOPSY | Biopsy | Tissue sampling | — |
| PROC_BIOPSY_BONE_MARROW | Bone Marrow Biopsy | BM biopsy | ORGAN_HEME |
| PROC_BIOPSY_LIVER | Liver Biopsy | Hepatic biopsy | ORGAN_HEPATIC |
| PROC_BIOPSY_KIDNEY | Kidney Biopsy | Renal biopsy | ORGAN_RENAL |
| PROC_BIOPSY_SKIN | Skin Biopsy | Cutaneous biopsy | ORGAN_DERM |
| PROC_BIOPSY_LYMPH_NODE | Lymph Node Biopsy | LN biopsy | ORGAN_HEME |
| **Therapeutic** |
| PROC_DIALYSIS | Dialysis | Renal replacement therapy | ORGAN_RENAL |
| PROC_HEMODIALYSIS | Hemodialysis | HD | ORGAN_RENAL |
| PROC_PERITONEAL_DIALYSIS | Peritoneal Dialysis | PD | ORGAN_RENAL |
| PROC_TRANSFUSION | Blood Transfusion | Transfusion | ORGAN_HEME |
| PROC_TRANSFUSION_RBC | RBC Transfusion | Red cell transfusion | ORGAN_HEME |
| PROC_TRANSFUSION_PLATELET | Platelet Transfusion | Platelet transfusion | ORGAN_HEME |
| PROC_TRANSFUSION_FFP | FFP Transfusion | Plasma transfusion | ORGAN_HEME |
| PROC_LUMBAR_PUNCTURE | Lumbar Puncture | Spinal tap | ORGAN_NEURO |
| PROC_PARACENTESIS | Paracentesis | Abdominal tap | ORGAN_GI |
| PROC_THORACENTESIS | Thoracentesis | Chest tap | ORGAN_RESPIRATORY |
| PROC_JOINT_INJECTION | Joint Injection | Intra-articular injection | ORGAN_MSK |
| PROC_EPIDURAL | Epidural Injection | Epidural steroid injection | ORGAN_MSK |
| PROC_NERVE_BLOCK | Nerve Block | Nerve block | ORGAN_NEURO |
| PROC_INTUBATION | Intubation | Endotracheal intubation | ORGAN_RESPIRATORY |
| PROC_VENTILATION | Mechanical Ventilation | Mechanical ventilation | ORGAN_RESPIRATORY |
| PROC_CPR | CPR | Cardiopulmonary resuscitation | ORGAN_CARDIAC |
| PROC_RADIATION | Radiation Therapy | RT | ORGAN_ONCOLOGIC |
| PROC_CHEMOTHERAPY_ADMIN | Chemotherapy Administration | Chemo infusion | ORGAN_ONCOLOGIC |
| PROC_PHYSICAL_THERAPY | Physical Therapy | PT | ORGAN_MSK |
| PROC_OCCUPATIONAL_THERAPY | Occupational Therapy | OT | ORGAN_MSK |
| PROC_OTHER | Other Procedure | Unclassified procedure | — |

### Events (EVENT_*)

| Tag ID | Display Name | Definition |
|--------|--------------|------------|
| EVENT_ENCOUNTER | Healthcare Encounter | Any clinical encounter |
| EVENT_OFFICE_VISIT | Office Visit | Outpatient visit |
| EVENT_ER_VISIT | Emergency Room Visit | ER visit |
| EVENT_URGENT_CARE | Urgent Care Visit | Urgent care visit |
| EVENT_HOSPITALIZATION | Hospitalization | Inpatient admission |
| EVENT_ICU | ICU Admission | Intensive care admission |
| EVENT_OBSERVATION | Observation Stay | Observation status |
| EVENT_DISCHARGE | Hospital Discharge | Discharge from hospital |
| EVENT_READMISSION | Readmission | Hospital readmission |
| EVENT_FOLLOWUP | Follow-up Visit | Follow-up appointment |
| EVENT_TELEHEALTH | Telehealth Visit | Virtual visit |
| EVENT_HOME_HEALTH | Home Health Visit | Home care visit |
| EVENT_SKILLED_NURSING | Skilled Nursing | SNF stay |
| EVENT_REHABILITATION | Rehabilitation | Rehab stay |
| EVENT_HOSPICE | Hospice | Hospice care |
| EVENT_DEATH | Death | Patient death |
| EVENT_OTHER | Other Event | Unclassified event |

---

## Axis 10: LAB CATEGORIES (LAB_*)

| Tag ID | Display Name | Common Tests | Units |
|--------|--------------|--------------|-------|
| LAB_RENAL_FUNCTION | Renal Function | Creatinine, BUN, eGFR, Cystatin C | mg/dL, mL/min/1.73m² |
| LAB_ELECTROLYTES | Electrolytes | Sodium, Potassium, Chloride, CO2, Calcium, Magnesium, Phosphorus | mEq/L, mg/dL |
| LAB_LIVER_FUNCTION | Liver Function | AST, ALT, ALP, GGT, Total bilirubin, Direct bilirubin, Albumin, Total protein | U/L, mg/dL, g/dL |
| LAB_CBC | Complete Blood Count | WBC, RBC, Hemoglobin, Hematocrit, Platelets, MCV, MCH, MCHC, RDW | K/µL, g/dL, %, fL, pg |
| LAB_CBC_DIFFERENTIAL | CBC Differential | Neutrophils, Lymphocytes, Monocytes, Eosinophils, Basophils | %, K/µL |
| LAB_LIPIDS | Lipid Panel | Total cholesterol, LDL, HDL, Triglycerides, Non-HDL | mg/dL |
| LAB_GLUCOSE_A1C | Glucose/HbA1c | Glucose (fasting/random), HbA1c, Fructosamine | mg/dL, % |
| LAB_COAGULATION | Coagulation | PT, INR, aPTT, Fibrinogen, D-dimer, Anti-Xa | seconds, ratio, mg/dL, ng/mL |
| LAB_THYROID | Thyroid Function | TSH, Free T4, Free T3, Total T4, Total T3, Thyroglobulin | µIU/mL, ng/dL |
| LAB_URINALYSIS | Urinalysis | pH, Specific gravity, Protein, Glucose, Blood, WBC, Bacteria, Nitrites | various |
| LAB_URINE_CULTURE | Urine Culture | Urine culture and sensitivity | CFU/mL |
| LAB_INFLAMMATORY_MARKERS | Inflammatory Markers | CRP, ESR, Procalcitonin | mg/L, mm/hr, ng/mL |
| LAB_CARDIAC_MARKERS | Cardiac Markers | Troponin, BNP, NT-proBNP, CK-MB | ng/mL, pg/mL |
| LAB_IRON_STUDIES | Iron Studies | Iron, TIBC, Ferritin, Transferrin saturation | µg/dL, ng/mL, % |
| LAB_B12_FOLATE | B12/Folate | Vitamin B12, Folate, Methylmalonic acid, Homocysteine | pg/mL, ng/mL |
| LAB_PANCREATIC | Pancreatic Enzymes | Amylase, Lipase | U/L |
| LAB_AUTOIMMUNE | Autoimmune Markers | ANA, RF, Anti-CCP, dsDNA, Complement C3/C4 | various |
| LAB_HEPATITIS | Hepatitis Serologies | HBsAg, HBsAb, HBcAb, HCV Ab, HCV RNA | reactive/nonreactive, IU/mL |
| LAB_HIV | HIV Testing | HIV Ab, HIV RNA, CD4 count | reactive/nonreactive, copies/mL, cells/µL |
| LAB_STI | STI Testing | RPR, VDRL, Chlamydia, Gonorrhea | reactive/nonreactive |
| LAB_BLOOD_CULTURE | Blood Culture | Blood culture and sensitivity | positive/negative |
| LAB_RESPIRATORY_CULTURE | Respiratory Culture | Sputum culture, BAL culture | positive/negative |
| LAB_STOOL | Stool Studies | Stool culture, C. diff, O&P, Fecal calprotectin, FOBT | various |
| LAB_TUMOR_MARKERS | Tumor Markers | PSA, CEA, CA-125, CA 19-9, AFP | ng/mL, U/mL |
| LAB_DRUG_LEVELS | Drug Levels | Vancomycin, Gentamicin, Digoxin, Phenytoin, Lithium, Valproate | µg/mL, ng/mL, mEq/L |
| LAB_TOXICOLOGY | Toxicology | Urine drug screen, Ethanol level | positive/negative, mg/dL |
| LAB_ABG | Arterial Blood Gas | pH, pCO2, pO2, HCO3, Base excess, O2 saturation | mmHg, mEq/L, % |
| LAB_CSF | Cerebrospinal Fluid | CSF protein, glucose, cell count, culture | mg/dL, cells/µL |
| LAB_GENETIC | Genetic Testing | Various genetic tests | varies |
| LAB_PREGNANCY | Pregnancy Testing | hCG (qualitative/quantitative) | positive/negative, mIU/mL |
| LAB_NUTRITIONAL | Nutritional Markers | Vitamin D (25-OH), Zinc, Prealbumin, Vitamin A | ng/mL, µg/dL, mg/dL |
| LAB_MALARIA | Malaria Test | Blood smear, Malaria RDT, Parasite count | positive/negative, parasites/µL |
| LAB_DENGUE | Dengue Test | NS1 antigen, Dengue IgM, Dengue IgG | positive/negative |
| LAB_TYPHOID | Typhoid Test | Widal, Typhidot | titre, positive/negative |
| LAB_TB | Tuberculosis Test | Sputum AFB smear, GeneXpert, TB culture, Mantoux, IGRA | positive/negative, mm |
| LAB_RESPIRATORY_VIRAL | Respiratory Virus Test | COVID-19 PCR, COVID-19 antigen, Influenza, RSV | positive/negative |
| LAB_BLOOD_GROUP | Blood Group | ABO group, Rh type, Crossmatch, Antibody screen | A/B/AB/O, positive/negative |
| LAB_HEMOGLOBINOPATHY | Hemoglobinopathy Test | Hemoglobin electrophoresis, Sickling test, HbF | %, positive/negative |
| LAB_G6PD | G6PD Test | G6PD activity | U/g Hb, deficient/normal |
| LAB_URIC_ACID | Uric Acid | Serum uric acid | mg/dL, µmol/L |
| LAB_OTHER | Other Laboratory | Unclassified lab | varies |

---

## Axis 11: VITAL TYPES (VITAL_*)

| Tag ID | Display Name | Definition | Typical Units | Normal Range |
|--------|--------------|------------|---------------|--------------|
| VITAL_BP | Blood Pressure | Systolic/Diastolic BP | mmHg | <120/80 |
| VITAL_BP_SYSTOLIC | Systolic Blood Pressure | Systolic BP | mmHg | <120 |
| VITAL_BP_DIASTOLIC | Diastolic Blood Pressure | Diastolic BP | mmHg | <80 |
| VITAL_BP_MAP | Mean Arterial Pressure | MAP | mmHg | 70-105 |
| VITAL_HEART_RATE | Heart Rate | Pulse | bpm | 60-100 |
| VITAL_RESPIRATORY_RATE | Respiratory Rate | RR | breaths/min | 12-20 |
| VITAL_TEMPERATURE | Temperature | Body temperature | °F or °C | 97.8-99.1°F |
| VITAL_O2_SAT | Oxygen Saturation | SpO2 | % | 95-100% |
| VITAL_WEIGHT | Weight | Body weight | kg or lb | varies |
| VITAL_HEIGHT | Height | Body height | cm or in | varies |
| VITAL_BMI | Body Mass Index | BMI | kg/m² | 18.5-24.9 |
| VITAL_PAIN_SCALE | Pain Scale | Pain score | 0-10 | 0 |
| VITAL_GLUCOSE_FINGER | Fingerstick Glucose | POC glucose | mg/dL | 70-100 |
| VITAL_MUAC | Mid-Upper Arm Circumference | MUAC, screening for malnutrition | cm or mm | varies by age |
| VITAL_HEAD_CIRCUMFERENCE | Head Circumference | Infant head circumference | cm | varies by age |
| VITAL_WAIST | Waist Circumference | Waist circumference | cm or in | varies |
| VITAL_FETAL_HEART_RATE | Fetal Heart Rate | Fetal heart rate | bpm | 110-160 |
| VITAL_FUNDAL_HEIGHT | Fundal Height | Symphysis-fundal height | cm | varies by week |
| VITAL_OTHER | Other Vital | Unclassified vital | varies | varies |

---

## Axis 12: SOCIAL HISTORY (SOCIAL_*)

Qualifies FACT_SOCIAL_HISTORY facts. Use with ASSERT_* (e.g. ASSERT_NEGATED for "never smoked", ASSERT_HISTORY_OF for "former smoker"). Use-disorder diagnoses are COND_* tags, not these.

| Tag ID | Display Name | Definition | Examples |
|--------|--------------|------------|----------|
| SOCIAL_TOBACCO | Tobacco Use | Smoking, vaping, chewing tobacco | 1 pack/day x 20 years, Quit 2015 |
| SOCIAL_ALCOHOL | Alcohol Use | Alcohol consumption | 2 glasses wine/week, Social drinker |
| SOCIAL_SUBSTANCE_USE | Substance Use | Recreational or illicit drug use | Cannabis weekly |
| SOCIAL_EXERCISE | Physical Activity | Exercise habits | Walks 30 min daily |
| SOCIAL_DIET | Diet | Dietary pattern | Vegetarian, Low sodium |
| SOCIAL_OCCUPATION | Occupation | Work and occupational exposures | Construction worker |
| SOCIAL_LIVING_SITUATION | Living Situation | Housing, household, caregiver support | Lives alone |
| SOCIAL_SEXUAL_HISTORY | Sexual History | Sexual activity and risk factors | — |

---

## Axis 13: DEMOGRAPHICS (DEMO_*)

Qualifies FACT_OBSERVATION facts that state patient demographics.

| Tag ID | Display Name | Definition | Examples |
|--------|--------------|------------|----------|
| DEMO_AGE | Age | Stated patient age or date of birth | 45 year old |
| DEMO_SEX | Sex | Stated patient sex | Female |
| DEMO_PREGNANCY_STATUS | Pregnancy Status | Stated pregnancy or lactation status | 12 weeks pregnant |

---

## Axis 14: ALLERGENS (ALLERGEN_*)

Non-drug allergens on FACT_ALLERGY facts. Drug allergies use the drug's MEDCLASS_* tag, so a search by drug class finds them.

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| ALLERGEN_FOOD | Food | Any food allergy | Food allergy | ORGAN_ALLERGY |
| ALLERGEN_PEANUT | Peanut | Peanut allergy | Peanut | ALLERGEN_FOOD |
| ALLERGEN_TREE_NUT | Tree Nut | Tree nut allergy | Cashew, Walnut, Almond | ALLERGEN_FOOD |
| ALLERGEN_MILK | Milk | Cow's milk allergy | Milk, Casein | ALLERGEN_FOOD |
| ALLERGEN_EGG | Egg | Egg allergy | Egg | ALLERGEN_FOOD |
| ALLERGEN_FISH | Fish | Fish allergy | Fish | ALLERGEN_FOOD |
| ALLERGEN_SHELLFISH | Shellfish | Shellfish allergy | Shrimp, Crab | ALLERGEN_FOOD |
| ALLERGEN_WHEAT | Wheat | Wheat or gluten allergy | Wheat | ALLERGEN_FOOD |
| ALLERGEN_SOY | Soy | Soy allergy | Soy | ALLERGEN_FOOD |
| ALLERGEN_SESAME | Sesame | Sesame allergy | Sesame | ALLERGEN_FOOD |
| ALLERGEN_LATEX | Latex | Latex allergy | Latex gloves | ORGAN_ALLERGY |
| ALLERGEN_INSECT_STING | Insect Sting | Insect venom allergy | Bee, Wasp, Fire ant | ORGAN_ALLERGY |
| ALLERGEN_ENVIRONMENTAL | Environmental | Airborne allergens | Pollen, Dust mite, Mold, Animal dander | ORGAN_ALLERGY |
| ALLERGEN_METAL | Metal | Contact allergy to metals | Nickel | ORGAN_ALLERGY |
| ALLERGEN_OTHER | Other Allergen | Unclassified non-drug allergen | - | ORGAN_ALLERGY |

---

## Tag Hierarchy

A tag's parents (the last column of each table) make the hierarchy: searching a tag finds its descendants. Parents are seeded into `canonical_tag_relation` as `is_a`.

The ontology holds no interaction, contraindication or other clinical rules. Those need specialist knowledge kept current, and belong to the apps built on NoEMR (`docs/design.md`, section 11).

---

## Fact Link Types

Facts are nodes; links are typed, directed edges between two facts of the same patient (Atomic Clinical Note graph). A link reads `source <link type> target`. `From`/`To` restrict the endpoint fact types (`*` = any). Every link may carry a free-text `rationale` (e.g. "renal clearance review") and its own confidence. Corrections (`supersedes_fact_id`) are not links.

| Link Type | Inverse | Description | From | To |
|-----------|---------|-------------|------|----|
| indicated_for | treated_by | Medication/procedure/instruction given for a condition or symptom (also "prescribed for") | FACT_MEDICATION, FACT_PROCEDURE, FACT_INSTRUCTION, FACT_DEVICE | FACT_CONDITION, FACT_SYMPTOM |
| caution_due_to | warrants_caution_for | Medication needs dose caution or closer monitoring because of a finding (renal clearance, hepatic function, interaction) | FACT_MEDICATION | FACT_LAB, FACT_VITAL, FACT_CONDITION, FACT_ALLERGY, FACT_OBSERVATION, FACT_MEDICATION |
| monitored_by | monitors | Condition or medication is tracked by a lab, vital or study | FACT_MEDICATION, FACT_CONDITION | FACT_LAB, FACT_VITAL, FACT_PROCEDURE, FACT_IMAGING_REPORT |
| manifested_by | evidence_for | Condition shows up as / is supported by a finding | FACT_CONDITION | FACT_LAB, FACT_VITAL, FACT_SYMPTOM, FACT_IMAGING_REPORT, FACT_OBSERVATION, FACT_FUNCTIONAL_STATUS |
| adverse_effect_of | caused_adverse_effect | Finding or condition is a side effect of a medication, procedure or vaccine | FACT_SYMPTOM, FACT_CONDITION, FACT_LAB, FACT_VITAL, FACT_ALLERGY, FACT_OBSERVATION | FACT_MEDICATION, FACT_PROCEDURE, FACT_IMMUNIZATION, FACT_DEVICE |
| caused_by | causes | Clinical cause other than a treatment side effect (complication, exposure, progression) | FACT_CONDITION, FACT_SYMPTOM, FACT_LAB, FACT_VITAL, FACT_OBSERVATION, FACT_IMAGING_REPORT | * |
| contraindicated_by | contraindicates | Medication should be avoided because of a condition, allergy or finding | FACT_MEDICATION | FACT_CONDITION, FACT_ALLERGY, FACT_LAB, FACT_VITAL, FACT_OBSERVATION |
| result_of | produced | Result or report produced by a procedure or encounter | FACT_LAB, FACT_IMAGING_REPORT, FACT_OBSERVATION, FACT_VITAL | FACT_PROCEDURE, FACT_ENCOUNTER |
| occurred_during | included | Fact was recorded during an encounter | * | FACT_ENCOUNTER |
| replaces | replaced_by | Therapy switch: a medication replaces another (not a data correction) | FACT_MEDICATION | FACT_MEDICATION |
| follow_up_of | followed_up_by | Instruction, encounter or test that follows up an earlier fact | FACT_INSTRUCTION, FACT_ENCOUNTER, FACT_LAB, FACT_PROCEDURE, FACT_IMAGING_REPORT | * |

---

## Code Mappings

Free external code systems each tag maps to, for export and reporting on demand: WHO ATC (drug classes), WHO ICD-11 (conditions), LOINC (vitals and lab panels). Codes stay optional on facts; NoEMR never requires them at ingest. `Match` is `exact` when the code and the tag mean the same thing and `broader` when the code covers more. `Verified` is `no` until the row has been checked against the publisher's browser (WHO ATC/DDD index, ICD-11 browser, LOINC search); unverified rows must not be used for statutory reporting. Licensed systems (SNOMED CT, RxNorm) are not mapped here; facts keep such codes in `external_codes` when a source already carries them. Drug identity across countries is the INN (`data.drug_name_inn`), not a brand.

| Tag | System | Code | Display | Match | Verified |
|-----|--------|------|---------|-------|----------|
| MEDCLASS_PENICILLIN | atc | J01C | Beta-lactam antibacterials, penicillins | exact | no |
| MEDCLASS_CEPHALOSPORIN_1GEN | atc | J01DB | First-generation cephalosporins | exact | no |
| MEDCLASS_CEPHALOSPORIN_2GEN | atc | J01DC | Second-generation cephalosporins | exact | no |
| MEDCLASS_CEPHALOSPORIN_3GEN | atc | J01DD | Third-generation cephalosporins | exact | no |
| MEDCLASS_CEPHALOSPORIN_4GEN | atc | J01DE | Fourth-generation cephalosporins | exact | no |
| MEDCLASS_MONOBACTAM | atc | J01DF | Monobactams | exact | no |
| MEDCLASS_CARBAPENEM | atc | J01DH | Carbapenems | exact | no |
| MEDCLASS_TETRACYCLINE | atc | J01AA | Tetracyclines | exact | no |
| MEDCLASS_MACROLIDE | atc | J01FA | Macrolides | exact | no |
| MEDCLASS_LINCOSAMIDE | atc | J01FF | Lincosamides | exact | no |
| MEDCLASS_AMINOGLYCOSIDE | atc | J01G | Aminoglycoside antibacterials | exact | no |
| MEDCLASS_QUINOLONE | atc | J01MA | Fluoroquinolones | broader | no |
| MEDCLASS_GLYCOPEPTIDE | atc | J01XA | Glycopeptide antibacterials | exact | no |
| MEDCLASS_NITROIMIDAZOLE | atc | J01XD | Imidazole derivatives | exact | no |
| MEDCLASS_NITROFURAN | atc | J01XE | Nitrofuran derivatives | exact | no |
| MEDCLASS_ANTIMALARIAL | atc | P01B | Antimalarials | exact | no |
| MEDCLASS_VACCINE | atc | J07 | Vaccines | exact | no |
| MEDCLASS_ACE_INHIBITOR | atc | C09A | ACE inhibitors, plain | exact | no |
| MEDCLASS_ARB | atc | C09C | Angiotensin II receptor blockers, plain | exact | no |
| MEDCLASS_BETA_BLOCKER | atc | C07A | Beta blocking agents | exact | no |
| MEDCLASS_BETA_BLOCKER_NONSELECTIVE | atc | C07AA | Beta blocking agents, non-selective | exact | no |
| MEDCLASS_BETA_BLOCKER_CARDIOSELECTIVE | atc | C07AB | Beta blocking agents, selective | exact | no |
| MEDCLASS_CCB | atc | C08 | Calcium channel blockers | exact | no |
| MEDCLASS_CCB_DIHYDROPYRIDINE | atc | C08CA | Dihydropyridine derivatives | exact | no |
| MEDCLASS_CCB_NONDIHYDROPYRIDINE | atc | C08D | Selective calcium channel blockers with direct cardiac effects | exact | no |
| MEDCLASS_DIURETIC | atc | C03 | Diuretics | exact | no |
| MEDCLASS_DIURETIC_THIAZIDE | atc | C03AA | Thiazides, plain | exact | no |
| MEDCLASS_DIURETIC_LOOP | atc | C03C | High-ceiling diuretics | exact | no |
| MEDCLASS_DIURETIC_POTASSIUM_SPARING | atc | C03D | Potassium-sparing agents | exact | no |
| MEDCLASS_STATIN | atc | C10AA | HMG CoA reductase inhibitors | exact | no |
| MEDCLASS_FIBRATE | atc | C10AB | Fibrates | exact | no |
| MEDCLASS_ANTIPLATELET | atc | B01AC | Platelet aggregation inhibitors excl. heparin | exact | no |
| MEDCLASS_ANTICOAGULANT_WARFARIN | atc | B01AA | Vitamin K antagonists | exact | no |
| MEDCLASS_ANTICOAGULANT_HEPARIN | atc | B01AB | Heparin group | exact | no |
| MEDCLASS_ANTICOAGULANT_DOAC | atc | B01AE | Direct thrombin inhibitors | broader | no |
| MEDCLASS_ANTICOAGULANT_DOAC | atc | B01AF | Direct factor Xa inhibitors | broader | no |
| MEDCLASS_DIGITALIS | atc | C01AA | Digitalis glycosides | exact | no |
| MEDCLASS_ANTIARRHYTHMIC | atc | C01B | Antiarrhythmics, class I and III | exact | no |
| MEDCLASS_ANTIARRHYTHMIC_CLASS_III | atc | C01BD | Antiarrhythmics, class III | exact | no |
| MEDCLASS_NITRATE | atc | C01DA | Organic nitrates | exact | no |
| MEDCLASS_ANTIDIABETIC | atc | A10 | Drugs used in diabetes | exact | no |
| MEDCLASS_INSULIN | atc | A10A | Insulins and analogues | exact | no |
| MEDCLASS_BIGUANIDE | atc | A10BA | Biguanides | exact | no |
| MEDCLASS_SULFONYLUREA | atc | A10BB | Sulfonylureas | exact | no |
| MEDCLASS_ALPHA_GLUCOSIDASE_INHIBITOR | atc | A10BF | Alpha glucosidase inhibitors | exact | no |
| MEDCLASS_TZD | atc | A10BG | Thiazolidinediones | exact | no |
| MEDCLASS_DPP4_INHIBITOR | atc | A10BH | Dipeptidyl peptidase 4 (DPP-4) inhibitors | exact | no |
| MEDCLASS_GLP1_AGONIST | atc | A10BJ | Glucagon-like peptide-1 (GLP-1) analogues | exact | no |
| MEDCLASS_SGLT2_INHIBITOR | atc | A10BK | Sodium-glucose co-transporter 2 (SGLT2) inhibitors | exact | no |
| MEDCLASS_THYROID_REPLACEMENT | atc | H03AA | Thyroid hormones | exact | no |
| MEDCLASS_ANTITHYROID | atc | H03B | Antithyroid preparations | exact | no |
| MEDCLASS_STEROID_SYSTEMIC | atc | H02AB | Glucocorticoids | exact | no |
| MEDCLASS_STEROID_INHALED | atc | R03BA | Glucocorticoids (inhalants) | exact | no |
| MEDCLASS_STEROID_NASAL | atc | R01AD | Corticosteroids (nasal) | exact | no |
| MEDCLASS_BISPHOSPHONATE | atc | M05BA | Bisphosphonates | exact | no |
| MEDCLASS_CONTRACEPTIVE | atc | G03A | Hormonal contraceptives for systemic use | exact | no |
| MEDCLASS_NSAID | atc | M01A | Anti-inflammatory and antirheumatic products, non-steroids | exact | no |
| MEDCLASS_NSAID_COX2_SELECTIVE | atc | M01AH | Coxibs | exact | no |
| MEDCLASS_ACETAMINOPHEN | atc | N02BE | Anilides | exact | no |
| MEDCLASS_OPIOID | atc | N02A | Opioids | exact | no |
| MEDCLASS_TRIPTAN | atc | N02CC | Selective serotonin (5HT1) agonists | exact | no |
| MEDCLASS_ANTIEPILEPTIC | atc | N03A | Antiepileptics | exact | no |
| MEDCLASS_LEVODOPA | atc | N04BA | Dopa and dopa derivatives | exact | no |
| MEDCLASS_DOPAMINE_AGONIST | atc | N04BC | Dopamine agonists | exact | no |
| MEDCLASS_MAO_B_INHIBITOR | atc | N04BD | Monoamine oxidase B inhibitors | exact | no |
| MEDCLASS_ANTIPSYCHOTIC | atc | N05A | Antipsychotics | exact | no |
| MEDCLASS_LITHIUM | atc | N05AN | Lithium | exact | no |
| MEDCLASS_BENZODIAZEPINE | atc | N05BA | Benzodiazepine derivatives (anxiolytics) | broader | no |
| MEDCLASS_TCA | atc | N06AA | Non-selective monoamine reuptake inhibitors | exact | no |
| MEDCLASS_SSRI | atc | N06AB | Selective serotonin reuptake inhibitors | exact | no |
| MEDCLASS_CHOLINESTERASE_INHIBITOR | atc | N06DA | Anticholinesterases | exact | no |
| MEDCLASS_LEUKOTRIENE_MODIFIER | atc | R03DC | Leukotriene receptor antagonists | exact | no |
| MEDCLASS_METHYLXANTHINE | atc | R03DA | Xanthines | exact | no |
| MEDCLASS_ANTIHISTAMINE_H1 | atc | R06A | Antihistamines for systemic use | exact | no |
| MEDCLASS_PPI | atc | A02BC | Proton pump inhibitors | exact | no |
| MEDCLASS_H2_BLOCKER | atc | A02BA | H2-receptor antagonists | exact | no |
| MEDCLASS_ANTIEMETIC_5HT3 | atc | A04AA | Serotonin (5HT3) antagonists | exact | no |
| MEDCLASS_LAXATIVE | atc | A06A | Drugs for constipation | exact | no |
| MEDCLASS_IRON | atc | B03A | Iron preparations | exact | no |
| MEDCLASS_TNF_INHIBITOR | atc | L04AB | Tumor necrosis factor alpha (TNF-alpha) inhibitors | exact | no |
| MEDCLASS_CALCINEURIN_INHIBITOR | atc | L04AD | Calcineurin inhibitors | exact | no |
| MEDCLASS_URICOSURIC | atc | M04AB | Preparations increasing uric acid excretion | exact | no |
| MEDCLASS_COLCHICINE | atc | M04AC | Preparations with no effect on uric acid metabolism | broader | no |
| MEDCLASS_5ARI | atc | G04CB | Testosterone-5-alpha reductase inhibitors | exact | no |
| COND_DIABETES_TYPE1 | icd11 | 5A10 | Type 1 diabetes mellitus | exact | no |
| COND_DIABETES_TYPE2 | icd11 | 5A11 | Type 2 diabetes mellitus | exact | no |
| COND_HYPOTHYROIDISM | icd11 | 5A00 | Hypothyroidism | exact | no |
| COND_HYPERTHYROIDISM | icd11 | 5A02 | Thyrotoxicosis | broader | no |
| COND_OBESITY | icd11 | 5B81 | Obesity | exact | no |
| COND_HYPERTENSION_ESSENTIAL | icd11 | BA00 | Essential hypertension | exact | no |
| COND_MI | icd11 | BA41 | Acute myocardial infarction | exact | no |
| COND_AFIB | icd11 | BC81.3 | Atrial fibrillation | exact | no |
| COND_ASTHMA | icd11 | CA23 | Asthma | exact | no |
| COND_COPD | icd11 | CA22 | Chronic obstructive pulmonary disease | exact | no |
| COND_PNEUMONIA | icd11 | CA40 | Pneumonia | exact | no |
| COND_GERD | icd11 | DA22 | Gastro-oesophageal reflux disease | exact | no |
| COND_AKI | icd11 | GB60 | Acute kidney failure | exact | no |
| COND_CKD | icd11 | GB61 | Chronic kidney disease | exact | no |
| COND_UTI | icd11 | GC08 | Urinary tract infection, site not specified | exact | no |
| COND_ANEMIA_IRON_DEFICIENCY | icd11 | 3A00 | Iron deficiency anaemia | exact | no |
| COND_RA | icd11 | FA20 | Rheumatoid arthritis | exact | no |
| COND_GOUT | icd11 | FA25 | Gout | exact | no |
| COND_EPILEPSY | icd11 | 8A60 | Epilepsy or seizures due to unknown cause | broader | no |
| COND_MIGRAINE | icd11 | 8A80 | Migraine | exact | no |
| COND_ALZHEIMERS | icd11 | 8A20 | Alzheimer disease | exact | no |
| COND_STROKE_ISCHEMIC | icd11 | 8B11 | Cerebral ischaemic stroke | exact | no |
| COND_COVID19 | icd11 | RA01 | COVID-19 | exact | no |
| VITAL_BP | loinc | 85354-9 | Blood pressure panel | exact | no |
| VITAL_BP_SYSTOLIC | loinc | 8480-6 | Systolic blood pressure | exact | no |
| VITAL_BP_DIASTOLIC | loinc | 8462-4 | Diastolic blood pressure | exact | no |
| VITAL_HEART_RATE | loinc | 8867-4 | Heart rate | exact | no |
| VITAL_RESPIRATORY_RATE | loinc | 9279-1 | Respiratory rate | exact | no |
| VITAL_TEMPERATURE | loinc | 8310-5 | Body temperature | exact | no |
| VITAL_O2_SAT | loinc | 59408-5 | Oxygen saturation in arterial blood by pulse oximetry | exact | no |
| VITAL_WEIGHT | loinc | 29463-7 | Body weight | exact | no |
| VITAL_HEIGHT | loinc | 8302-2 | Body height | exact | no |
| VITAL_BMI | loinc | 39156-5 | Body mass index | exact | no |
| VITAL_PAIN_SCALE | loinc | 72514-3 | Pain severity 0-10 verbal numeric rating | exact | no |
| LAB_CBC | loinc | 58410-2 | CBC panel - Blood by automated count | exact | no |
| LAB_LIPIDS | loinc | 24331-1 | Lipid panel | exact | no |
| LAB_LIVER_FUNCTION | loinc | 24325-3 | Hepatic function panel | exact | no |
| LAB_RENAL_FUNCTION | loinc | 24362-6 | Renal function panel | exact | no |
| LAB_ELECTROLYTES | loinc | 24326-1 | Electrolytes panel | exact | no |
| LAB_URINALYSIS | loinc | 24356-8 | Urinalysis complete panel | exact | no |

---

## Version History

| Version | Date | Changes |
|---------|------|---------|
| v2.0 | 2026-01 | Initial comprehensive release with ~600 tags |
| v2.1 | 2026-10 | Single source of truth moved to `ontology/`; generated `tags.json`; fixed relations that referenced undefined tags (WARFARIN, METFORMIN, CONTRAST, ANGIOEDEMA); added PROC_ECG, SYMPTOM_DIAPHORESIS, LAB_NUTRITIONAL, SOCIAL_* and DEMO_* axes used by the examples |
| v2.2 | 2026-10 | Fact link types (Atomic Clinical Note graph edges between facts) |
| v2.3 | 2026-10 | Polarity moved to the fact envelope (`assertion` field; ASSERT_* tags must agree); code mappings to free systems (ATC, ICD-11, LOINC), all unverified |
| v2.4 | 2026-12 | Wider coverage for primary care outside the US: infectious and tropical disease, pregnancy, newborn and child health, eye, ENT, blood disorders, injuries; tuberculosis, deworming and emergency medicines; one tag per vaccine; ALLERGEN_* axis; tests and measurements; many more interaction rules with a moderate level (`caution_with`), not clinically reviewed |
| v2.5 | 2026-12 | All interaction and contraindication rules removed (`affects`, `interacts_with`, `caution_with`, `contraindicated_with`, `use_with_caution`): clinical rules belong to apps. No tag changed |

---

## Appendix: Tag Count Summary

| Axis | Count |
|------|-------|
| FACT_TYPE | 16 |
| ORGAN_SYSTEM | 24 |
| ASSERTION | 12 |
| TEMPORALITY | 13 |
| SEVERITY | 6 |
| MEDCLASS | 284 |
| COND | 370 |
| SYMPTOM | 126 |
| PROC | 88 |
| EVENT | 17 |
| LAB | 41 |
| VITAL | 19 |
| SOCIAL | 8 |
| DEMO | 3 |
| ALLERGEN | 15 |
| **TOTAL** | **1042** |
